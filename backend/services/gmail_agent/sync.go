package gmail_agent

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/janayuv/import-manager-next/backend/crypto"
	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/database/transactions"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/security"
)

const (
	gmailMaxResults        = 50
	maxAttachmentBytes     = 15 * 1024 * 1024
	gmailSyncTimeout       = 3 * time.Minute
	eventGmailPrepNeeded   = "gmail:prep_needed"
	eventGmailSyncUpdated  = "gmail:sync_updated"
	syncStatusSuccess      = "SUCCESS"
	syncStatusPartial      = "PARTIAL"
	syncStatusFailed       = "FAILED"
	emailStatusPendingPrep = "PENDING_PREP"
	emailStatusPendingAI   = "PENDING_AI"
	attPrepPending         = "PENDING"
	attPrepReady           = "READY"
	attPrepUnsupported     = "UNSUPPORTED"
	attPrepFailed          = "FAILED"
)

var (
	reStyleBlock   = regexp.MustCompile(`(?is)<style[^>]*>.*?</style>`)
	reScriptBlock  = regexp.MustCompile(`(?is)<script[^>]*>.*?</script>`)
	reBlockBreak   = regexp.MustCompile(`(?is)<\s*(br\s*/?|/?p|/?div|/?tr|/?li|/?h[1-6]|/?blockquote)\b[^>]*>`)
	reHTMLTag      = regexp.MustCompile(`(?s)<[^>]*>`)
	reMultiNewline = regexp.MustCompile(`\n{3,}`)
	reMultiSpace   = regexp.MustCompile(`[ \t]{2,}`)
	reFwdMarker    = regexp.MustCompile(`(?i)^\s*(?:[-*_]{2,}\s*(?:forwarded message|original message)\s*[-*_]*|begin forwarded message:?)\s*$`)
	reHeaderFrom   = regexp.MustCompile(`(?i)^from:\s*(.+)$`)
	reHeaderOther  = regexp.MustCompile(`(?i)^(?:sent|date|to|subject|cc):\s*`)
)

type gmailListResponse struct {
	Messages []struct {
		ID       string `json:"id"`
		ThreadID string `json:"threadId"`
	} `json:"messages"`
}

type gmailHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type gmailBody struct {
	AttachmentID string `json:"attachmentId"`
	Size         int64  `json:"size"`
	Data         string `json:"data"`
}

type gmailMimePart struct {
	PartID   string          `json:"partId"`
	MimeType string          `json:"mimeType"`
	Filename string          `json:"filename"`
	Headers  []gmailHeader   `json:"headers"`
	Body     gmailBody       `json:"body"`
	Parts    []gmailMimePart `json:"parts"`
}

type gmailMessage struct {
	ID           string        `json:"id"`
	ThreadID     string        `json:"threadId"`
	Snippet      string        `json:"snippet"`
	InternalDate string        `json:"internalDate"`
	Payload      gmailMimePart `json:"payload"`
}

type gmailAttachmentResponse struct {
	Size int64  `json:"size"`
	Data string `json:"data"`
}

type rawAttachmentPart struct {
	Filename     string
	MimeType     string
	Size         int64
	AttachmentID string
	InlineData   string
}

type stagedAttachment struct {
	ID                string
	GmailAttachmentID string
	Filename          string
	MimeType          string
	SizeBytes         int64
	EncryptedPayload  []byte
	ExtractedText     string
	PrepStatus        string
	PrepError         string
}

type parsedEmailRecord struct {
	EmailID          string
	GmailMessageID   string
	GmailThreadID    string
	FromHeader       string
	ForwardedFrom    string
	Subject          string
	ReceivedAt       string
	Snippet          string
	BodyText         string
	ProcessingStatus string
	Attachments      []stagedAttachment
}

// SyncNow manually polls the connected Gmail account for new logistics emails and stages them encrypted in SQLCipher.
func (s *Service) SyncNow() (models.GmailSyncResult, error) {
	sess, err := s.security.RequirePermission(security.PermDataWrite)
	if err != nil {
		return models.GmailSyncResult{}, err
	}
	if s.isRestoring() {
		return models.GmailSyncResult{}, connection.ErrRestoreInProgress
	}
	if !s.syncMu.TryLock() {
		return models.GmailSyncResult{}, gmailErr("a Gmail sync is already in progress", nil)
	}
	defer s.syncMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), gmailSyncTimeout)
	defer cancel()
	return s.executeSync(ctx, sess.UserID)
}

// RunScheduledSync runs a background Gmail poll if enabled, connected, idle under RestoreControl, and due by PollingIntervalMinutes.
func (s *Service) RunScheduledSync(ctx context.Context) error {
	if s.isRestoring() {
		return nil
	}
	db := s.activeDB()
	companyID := s.activeCompanyID()
	if db == nil {
		return nil
	}
	cfg, err := loadConfigFromDB(db)
	if err != nil {
		return err
	}
	if !cfg.Enabled || cfg.PollingIntervalMinutes <= 0 {
		return nil
	}
	st := s.getOAuthStatusUnlocked(db, companyID)
	if !st.Connected {
		return nil
	}
	if cfg.LastSyncAt != "" {
		if lastTS, ok := parseSyncTimestamp(cfg.LastSyncAt); ok {
			if time.Since(lastTS) < time.Duration(cfg.PollingIntervalMinutes)*time.Minute {
				return nil
			}
		}
	}
	if !s.syncMu.TryLock() {
		return nil
	}
	defer s.syncMu.Unlock()

	// Re-check restore barrier after acquiring lock.
	if s.isRestoring() {
		return nil
	}
	_, syncErr := s.executeSync(ctx, "scheduler")
	return syncErr
}

// ListPendingAttachmentPreps returns attachments waiting for frontend PDF/xlsx/image preparation.
func (s *Service) ListPendingAttachmentPreps() ([]models.GmailPendingAttachment, error) {
	if _, err := s.security.RequirePermission(security.PermDataRead); err != nil {
		return nil, err
	}
	db := s.activeDB()
	if db == nil {
		return nil, gmailErr("database handle unavailable", nil)
	}
	rows, err := db.Query(`
		SELECT a.id, a.email_id, a.filename, a.mime_type, a.size_bytes, a.prep_status
		FROM gmail_agent_attachments a
		INNER JOIN gmail_agent_emails e ON e.id = a.email_id
		WHERE a.prep_status = ? AND e.processing_status = ?
		ORDER BY e.received_at ASC, a.created_at ASC`,
		attPrepPending, emailStatusPendingPrep,
	)
	if err != nil {
		return nil, gmailErr("list pending attachments", err)
	}
	defer rows.Close()

	out := make([]models.GmailPendingAttachment, 0)
	for rows.Next() {
		var item models.GmailPendingAttachment
		if err := rows.Scan(&item.ID, &item.EmailID, &item.Filename, &item.MimeType, &item.SizeBytes, &item.PrepStatus); err != nil {
			return nil, gmailErr("scan pending attachment", err)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, gmailErr("iterate pending attachments", err)
	}
	return out, nil
}

// GetAttachmentPayload decrypts and returns a staged attachment's bytes (standard base64) and extraction metadata.
func (s *Service) GetAttachmentPayload(attachmentID string) (models.GmailAttachmentPayload, error) {
	if _, err := s.security.RequirePermission(security.PermDataRead); err != nil {
		return models.GmailAttachmentPayload{}, err
	}
	id := strings.TrimSpace(attachmentID)
	if id == "" {
		return models.GmailAttachmentPayload{}, gmailErr("attachmentId is required", nil)
	}
	db := s.activeDB()
	if db == nil {
		return models.GmailAttachmentPayload{}, gmailErr("database handle unavailable", nil)
	}

	var out models.GmailAttachmentPayload
	var encBlob []byte
	err := db.QueryRow(`
		SELECT id, email_id, filename, mime_type, size_bytes, encrypted_payload, extracted_text, prep_status, prep_error
		FROM gmail_agent_attachments
		WHERE id = ?`, id,
	).Scan(
		&out.ID, &out.EmailID, &out.Filename, &out.MimeType, &out.SizeBytes,
		&encBlob, &out.ExtractedText, &out.PrepStatus, &out.PrepError,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return models.GmailAttachmentPayload{}, gmailErr("attachment not found", nil)
	}
	if err != nil {
		return models.GmailAttachmentPayload{}, gmailErr("load attachment payload", err)
	}

	if len(encBlob) > 0 {
		if s.dbKey == "" {
			return models.GmailAttachmentPayload{}, gmailErr("database encryption key unavailable", nil)
		}
		plain, decErr := crypto.DecryptBytesAESGCM(encBlob, []byte(s.dbKey))
		if decErr != nil {
			return models.GmailAttachmentPayload{}, gmailErr("decrypt attachment payload", decErr)
		}
		out.Base64Data = base64.StdEncoding.EncodeToString(plain)
	}
	return out, nil
}

func (s *Service) executeSync(ctx context.Context, actorUserID string) (models.GmailSyncResult, error) {
	db := s.activeDB()
	companyID := s.activeCompanyID()
	if db == nil {
		return models.GmailSyncResult{}, gmailErr("database handle unavailable", nil)
	}
	syncedAt := time.Now().UTC().Format(time.RFC3339)
	res := models.GmailSyncResult{SyncedAt: syncedAt}

	cfg, err := loadConfigFromDB(db)
	if err != nil {
		return res, err
	}

	tok, err := s.ensureValidAccessTokenFor(ctx, db, companyID)
	if err != nil {
		s.saveSyncMetadataForCompany(db, companyID, syncedAt, syncStatusFailed, err.Error(), 0)
		return res, err
	}

	query := buildGmailQuery(cfg)
	msgRefs, tok, err := s.listMessageIDs(ctx, db, companyID, tok, query)
	if err != nil {
		s.saveSyncMetadataForCompany(db, companyID, syncedAt, syncStatusFailed, err.Error(), 0)
		return res, err
	}
	res.FetchedCount = len(msgRefs)

	for _, ref := range msgRefs {
		if err := ctx.Err(); err != nil {
			res.ErrorCount++
			res.Errors = append(res.Errors, err.Error())
			break
		}
		if s.isRestoring() {
			return res, connection.ErrRestoreInProgress
		}
		if s.activeCompanyID() != companyID {
			return res, gmailErr("active company changed during Gmail sync", nil)
		}

		exists, exErr := emailExistsByGmailID(ctx, db, ref.ID)
		if exErr != nil {
			res.ErrorCount++
			res.Errors = append(res.Errors, fmt.Sprintf("check duplicate %s: %v", ref.ID, exErr))
			continue
		}
		if exists {
			res.SkippedCount++
			continue
		}

		var msg gmailMessage
		msg, tok, err = s.getFullMessage(ctx, db, companyID, tok, ref.ID)
		if err != nil {
			res.ErrorCount++
			res.Errors = append(res.Errors, fmt.Sprintf("fetch message %s: %v", ref.ID, err))
			continue
		}

		fromHeader := headerValue(msg.Payload.Headers, "From")
		if len(cfg.AllowedSenders) > 0 && !senderMatchesAllowed(fromHeader, cfg.AllowedSenders) {
			res.SkippedCount++
			continue
		}

		rec, nextTok, parseErr := s.buildParsedEmailRecord(ctx, db, companyID, tok, msg)
		tok = nextTok
		if parseErr != nil {
			res.ErrorCount++
			res.Errors = append(res.Errors, fmt.Sprintf("parse message %s: %v", ref.ID, parseErr))
			continue
		}

		if s.isRestoring() {
			return res, connection.ErrRestoreInProgress
		}
		if s.activeCompanyID() != companyID {
			return res, gmailErr("active company changed during Gmail sync", nil)
		}
		if insErr := insertStagedEmailTx(ctx, db, rec); insErr != nil {
			res.ErrorCount++
			res.Errors = append(res.Errors, fmt.Sprintf("stage message %s: %v", ref.ID, insErr))
			continue
		}

		res.NewEmailsCount++
		if rec.ProcessingStatus == emailStatusPendingPrep {
			res.PendingPrepCount++
		} else {
			res.PendingAICount++
		}
	}

	if s.isRestoring() {
		return res, connection.ErrRestoreInProgress
	}

	if s.getAIExtractor(actorUserID == "scheduler") != nil {
		processed, procErr := s.processPendingAIEmails(ctx, actorUserID)
		res.ProcessedCount = processed
		if processed > 0 {
			if res.PendingAICount >= processed {
				res.PendingAICount -= processed
			} else {
				res.PendingAICount = 0
			}
		}
		if procErr != nil {
			if errors.Is(procErr, connection.ErrRestoreInProgress) {
				return res, procErr
			}
			res.ErrorCount++
			res.Errors = append(res.Errors, procErr.Error())
		}
	}

	if s.isRestoring() {
		return res, connection.ErrRestoreInProgress
	}

	syncStatus := syncStatusSuccess
	syncErrMsg := ""
	if res.ErrorCount > 0 {
		syncErrMsg = strings.Join(res.Errors, "; ")
		if res.NewEmailsCount > 0 || res.ProcessedCount > 0 {
			syncStatus = syncStatusPartial
		} else {
			syncStatus = syncStatusFailed
		}
	}
	s.saveSyncMetadataForCompany(db, companyID, syncedAt, syncStatus, syncErrMsg, res.NewEmailsCount)

	if s.audit != nil && (res.NewEmailsCount > 0 || res.ProcessedCount > 0) && s.activeCompanyID() == companyID {
		_ = s.audit.RecordTableAudit("gmail_agent", "sync", "SYNC", actorUserID, nil, map[string]any{
			"fetched":          res.FetchedCount,
			"newEmails":        res.NewEmailsCount,
			"skipped":          res.SkippedCount,
			"pendingPrepCount": res.PendingPrepCount,
			"pendingAiCount":   res.PendingAICount,
			"processedCount":   res.ProcessedCount,
		}, nil)
	}

	if res.PendingPrepCount > 0 {
		s.emitEvent(eventGmailPrepNeeded, map[string]any{
			"pendingPrepCount": res.PendingPrepCount,
			"syncedAt":         syncedAt,
		})
	}
	if res.NewEmailsCount > 0 || res.ProcessedCount > 0 {
		s.emitEvent(eventGmailSyncUpdated, res)
	}

	return res, nil
}

func (s *Service) saveSyncMetadataForCompany(db *sql.DB, expectedCompanyID, syncedAt, status, errMsg string, newCount int) {
	if db == nil || s.isRestoring() || s.activeCompanyID() != expectedCompanyID {
		return
	}
	cfg, err := loadConfigFromDB(db)
	if err != nil {
		return
	}
	cfg.LastSyncAt = syncedAt
	cfg.LastSyncStatus = status
	cfg.LastSyncError = errMsg
	cfg.LastSyncNewCount = newCount
	raw, err := json.Marshal(cfg)
	if err != nil {
		return
	}
	_, _ = db.Exec(`
		INSERT INTO app_settings (key, value, updated_at)
		VALUES (?, ?, strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		gmailAgentConfigKey, string(raw),
	)
}

func buildGmailQuery(cfg models.GmailAgentConfig) string {
	lookback := cfg.LookbackDays
	if lookback <= 0 {
		lookback = defaultLookbackDays
	} else if lookback > maxLookbackDays {
		lookback = maxLookbackDays
	}
	afterUnix := time.Now().UTC().Add(-time.Duration(lookback) * 24 * time.Hour).Unix()
	parts := []string{fmt.Sprintf("after:%d", afterUnix)}
	if len(cfg.AllowedSenders) > 0 {
		parts = append(parts, "from:("+strings.Join(cfg.AllowedSenders, " OR ")+")")
	}
	return strings.Join(parts, " ")
}

func (s *Service) listMessageIDs(ctx context.Context, db *sql.DB, companyID string, tok storedTokens, query string) ([]struct {
	ID       string `json:"id"`
	ThreadID string `json:"threadId"`
}, storedTokens, error) {
	q := url.Values{}
	q.Set("q", query)
	q.Set("maxResults", strconv.Itoa(gmailMaxResults))
	endpoint := strings.TrimRight(s.APIBaseURL, "/") + "/gmail/v1/users/me/messages?" + q.Encode()

	resp, updatedTok, err := s.doAuthorizedFor(ctx, db, companyID, tok, func(accessToken string) (*http.Request, error) {
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if reqErr != nil {
			return nil, gmailErr("build messages.list request", reqErr)
		}
		req.Header.Set("Authorization", "Bearer "+accessToken)
		return req, nil
	})
	if err != nil {
		return nil, updatedTok, gmailErr("messages.list request failed", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, updatedTok, gmailErr(fmt.Sprintf("messages.list HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body))), nil)
	}
	var parsed gmailListResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, updatedTok, gmailErr("parse messages.list response", err)
	}
	return parsed.Messages, updatedTok, nil
}

func (s *Service) getFullMessage(ctx context.Context, db *sql.DB, companyID string, tok storedTokens, messageID string) (gmailMessage, storedTokens, error) {
	endpoint := fmt.Sprintf("%s/gmail/v1/users/me/messages/%s?format=full", strings.TrimRight(s.APIBaseURL, "/"), url.PathEscape(messageID))
	resp, updatedTok, err := s.doAuthorizedFor(ctx, db, companyID, tok, func(accessToken string) (*http.Request, error) {
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if reqErr != nil {
			return nil, gmailErr("build messages.get request", reqErr)
		}
		req.Header.Set("Authorization", "Bearer "+accessToken)
		return req, nil
	})
	if err != nil {
		return gmailMessage{}, updatedTok, gmailErr("messages.get request failed", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 32*1024*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return gmailMessage{}, updatedTok, gmailErr(fmt.Sprintf("messages.get HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body))), nil)
	}
	var parsed gmailMessage
	if err := json.Unmarshal(body, &parsed); err != nil {
		return gmailMessage{}, updatedTok, gmailErr("parse messages.get response", err)
	}
	return parsed, updatedTok, nil
}

func (s *Service) getAttachmentBytes(ctx context.Context, db *sql.DB, companyID string, tok storedTokens, messageID, attachmentID string) ([]byte, storedTokens, error) {
	endpoint := fmt.Sprintf("%s/gmail/v1/users/me/messages/%s/attachments/%s",
		strings.TrimRight(s.APIBaseURL, "/"),
		url.PathEscape(messageID),
		url.PathEscape(attachmentID),
	)
	resp, updatedTok, err := s.doAuthorizedFor(ctx, db, companyID, tok, func(accessToken string) (*http.Request, error) {
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if reqErr != nil {
			return nil, gmailErr("build attachments.get request", reqErr)
		}
		req.Header.Set("Authorization", "Bearer "+accessToken)
		return req, nil
	})
	if err != nil {
		return nil, updatedTok, gmailErr("attachments.get request failed", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 28*1024*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, updatedTok, gmailErr(fmt.Sprintf("attachments.get HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body))), nil)
	}
	var parsed gmailAttachmentResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, updatedTok, gmailErr("parse attachments.get response", err)
	}
	raw, err := decodeBase64URL(parsed.Data)
	if err != nil {
		return nil, updatedTok, gmailErr("decode attachment base64url", err)
	}
	return raw, updatedTok, nil
}

func (s *Service) buildParsedEmailRecord(ctx context.Context, db *sql.DB, companyID string, tok storedTokens, msg gmailMessage) (parsedEmailRecord, storedTokens, error) {
	emailID := "EML-" + uuid.NewString()
	fromHeader := headerValue(msg.Payload.Headers, "From")
	subject := headerValue(msg.Payload.Headers, "Subject")
	receivedAt := resolveReceivedAt(headerValue(msg.Payload.Headers, "Date"), msg.InternalDate)

	var plainParts []string
	var htmlParts []string
	var rawAttachments []rawAttachmentPart
	walkMimeParts(msg.Payload, &plainParts, &htmlParts, &rawAttachments)

	bodyText := strings.TrimSpace(strings.Join(plainParts, "\n\n"))
	if bodyText == "" && len(htmlParts) > 0 {
		bodyText = stripHTML(strings.Join(htmlParts, "\n"))
	}
	forwardedFrom := parseForwardedFrom(bodyText)

	staged := make([]stagedAttachment, 0, len(rawAttachments))
	hasPending := false

	for _, part := range rawAttachments {
		att, nextTok, err := s.stageAttachmentPart(ctx, db, companyID, tok, msg.ID, part)
		tok = nextTok
		if err != nil {
			return parsedEmailRecord{}, tok, err
		}
		if att.PrepStatus == attPrepPending {
			hasPending = true
		}
		staged = append(staged, att)
	}

	procStatus := emailStatusPendingAI
	if hasPending {
		procStatus = emailStatusPendingPrep
	}

	return parsedEmailRecord{
		EmailID:          emailID,
		GmailMessageID:   msg.ID,
		GmailThreadID:    msg.ThreadID,
		FromHeader:       fromHeader,
		ForwardedFrom:    forwardedFrom,
		Subject:          subject,
		ReceivedAt:       receivedAt,
		Snippet:          html.UnescapeString(msg.Snippet),
		BodyText:         bodyText,
		ProcessingStatus: procStatus,
		Attachments:      staged,
	}, tok, nil
}

func (s *Service) stageAttachmentPart(ctx context.Context, db *sql.DB, companyID string, tok storedTokens, messageID string, part rawAttachmentPart) (stagedAttachment, storedTokens, error) {
	attID := "ATT-" + uuid.NewString()
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(part.Filename)))
	mimeType := strings.TrimSpace(part.MimeType)
	if mimeType == "" {
		mimeType = fallbackMimeForExt(ext)
	}

	base := stagedAttachment{
		ID:                attID,
		GmailAttachmentID: part.AttachmentID,
		Filename:          part.Filename,
		MimeType:          mimeType,
		SizeBytes:         part.Size,
	}

	if ext == ".xls" {
		base.PrepStatus = attPrepUnsupported
		base.PrepError = "Legacy binary .xls files are not supported. Please convert to .xlsx or PDF."
		return base, tok, nil
	}

	if !isSupportedExtension(ext) {
		base.PrepStatus = attPrepUnsupported
		if ext == "" {
			base.PrepError = "Unsupported attachment without a recognized file extension."
		} else {
			base.PrepError = fmt.Sprintf("Unsupported attachment format %q.", ext)
		}
		return base, tok, nil
	}

	if part.Size > maxAttachmentBytes {
		base.PrepStatus = attPrepFailed
		base.PrepError = "Attachment exceeds the 15 MB size limit."
		return base, tok, nil
	}

	var rawBytes []byte
	var err error
	if part.InlineData != "" {
		rawBytes, err = decodeBase64URL(part.InlineData)
		if err != nil {
			base.PrepStatus = attPrepFailed
			base.PrepError = fmt.Sprintf("Failed to decode inline attachment: %v", err)
			return base, tok, nil
		}
	} else if part.AttachmentID != "" {
		rawBytes, tok, err = s.getAttachmentBytes(ctx, db, companyID, tok, messageID, part.AttachmentID)
		if err != nil {
			return stagedAttachment{}, tok, err
		}
	}

	if int64(len(rawBytes)) > maxAttachmentBytes {
		base.SizeBytes = int64(len(rawBytes))
		base.PrepStatus = attPrepFailed
		base.PrepError = "Attachment exceeds the 15 MB size limit."
		return base, tok, nil
	}
	if len(rawBytes) > 0 {
		base.SizeBytes = int64(len(rawBytes))
		if s.dbKey == "" {
			return stagedAttachment{}, tok, gmailErr("database encryption key unavailable", nil)
		}
		enc, encErr := crypto.EncryptBytesAESGCM(rawBytes, []byte(s.dbKey))
		if encErr != nil {
			return stagedAttachment{}, tok, gmailErr("encrypt attachment payload", encErr)
		}
		base.EncryptedPayload = enc
	}

	switch ext {
	case ".csv", ".txt":
		base.PrepStatus = attPrepReady
		base.ExtractedText = sanitizeUTF8(rawBytes)
	default:
		base.PrepStatus = attPrepPending
	}
	return base, tok, nil
}

func isSupportedExtension(ext string) bool {
	switch ext {
	case ".pdf", ".xlsx", ".xlsm", ".csv", ".txt", ".png", ".jpg", ".jpeg", ".webp":
		return true
	default:
		return false
	}
}

func fallbackMimeForExt(ext string) string {
	switch ext {
	case ".pdf":
		return "application/pdf"
	case ".xlsx":
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	case ".csv":
		return "text/csv"
	case ".txt":
		return "text/plain"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".xls":
		return "application/vnd.ms-excel"
	default:
		return "application/octet-stream"
	}
}

func walkMimeParts(part gmailMimePart, plainParts, htmlParts *[]string, attachments *[]rawAttachmentPart) {
	filename := strings.TrimSpace(part.Filename)
	mimeType := strings.ToLower(strings.TrimSpace(strings.Split(part.MimeType, ";")[0]))
	if filename != "" || part.Body.AttachmentID != "" {
		if filename == "" {
			filename = defaultFilenameForMime(mimeType)
		}
		*attachments = append(*attachments, rawAttachmentPart{
			Filename:     filename,
			MimeType:     mimeType,
			Size:         part.Body.Size,
			AttachmentID: part.Body.AttachmentID,
			InlineData:   part.Body.Data,
		})
		return
	}

	switch mimeType {
	case "text/plain":
		if part.Body.Data != "" {
			if decoded, err := decodeBase64URL(part.Body.Data); err == nil {
				txt := strings.TrimSpace(sanitizeUTF8(decoded))
				if txt != "" {
					*plainParts = append(*plainParts, txt)
				}
			}
		}
	case "text/html":
		if part.Body.Data != "" {
			if decoded, err := decodeBase64URL(part.Body.Data); err == nil {
				h := strings.TrimSpace(sanitizeUTF8(decoded))
				if h != "" {
					*htmlParts = append(*htmlParts, h)
				}
			}
		}
	}

	for _, child := range part.Parts {
		walkMimeParts(child, plainParts, htmlParts, attachments)
	}
}

func defaultFilenameForMime(mimeType string) string {
	switch mimeType {
	case "application/pdf":
		return "attachment.pdf"
	case "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":
		return "attachment.xlsx"
	case "application/vnd.ms-excel":
		return "attachment.xls"
	case "text/csv":
		return "attachment.csv"
	case "text/plain":
		return "attachment.txt"
	case "image/png":
		return "attachment.png"
	case "image/jpeg", "image/jpg":
		return "attachment.jpg"
	case "image/webp":
		return "attachment.webp"
	default:
		return "attachment.bin"
	}
}

func decodeBase64URL(raw string) ([]byte, error) {
	cleaned := strings.NewReplacer("\r", "", "\n", "", " ", "", "\t", "").Replace(raw)
	cleaned = strings.TrimRight(cleaned, "=")
	if cleaned == "" {
		return []byte{}, nil
	}
	if b, err := base64.RawURLEncoding.DecodeString(cleaned); err == nil {
		return b, nil
	}
	return base64.RawStdEncoding.DecodeString(cleaned)
}

func sanitizeUTF8(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	return strings.ToValidUTF8(string(b), "\uFFFD")
}

func stripHTML(raw string) string {
	s := reStyleBlock.ReplaceAllString(raw, " ")
	s = reScriptBlock.ReplaceAllString(s, " ")
	s = reBlockBreak.ReplaceAllString(s, "\n")
	s = reHTMLTag.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")

	lines := strings.Split(s, "\n")
	for i, line := range lines {
		line = reMultiSpace.ReplaceAllString(line, " ")
		lines[i] = strings.TrimSpace(line)
	}
	joined := strings.Join(lines, "\n")
	joined = reMultiNewline.ReplaceAllString(joined, "\n\n")
	return strings.TrimSpace(joined)
}

func parseForwardedFrom(body string) string {
	normalized := strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(normalized, "\n")

	for i, rawLine := range lines {
		cleaned := strings.TrimSpace(strings.TrimLeft(rawLine, "> "))
		if !reFwdMarker.MatchString(cleaned) {
			continue
		}
		limit := min(len(lines), i+15)
		for j := i + 1; j < limit; j++ {
			cand := strings.TrimSpace(strings.TrimLeft(lines[j], "> "))
			if cand == "" {
				continue
			}
			if m := reHeaderFrom.FindStringSubmatch(cand); len(m) == 2 {
				return strings.TrimSpace(m[1])
			}
		}
	}

	// Fallback: detect standard From: + Date:/Sent:/To:/Subject: block without banner.
	for i, rawLine := range lines {
		cand := strings.TrimSpace(strings.TrimLeft(rawLine, "> "))
		m := reHeaderFrom.FindStringSubmatch(cand)
		if len(m) != 2 {
			continue
		}
		limit := min(len(lines), i+5)
		for j := i + 1; j < limit; j++ {
			next := strings.TrimSpace(strings.TrimLeft(lines[j], "> "))
			if reHeaderOther.MatchString(next) {
				return strings.TrimSpace(m[1])
			}
		}
	}
	return ""
}

func headerValue(headers []gmailHeader, name string) string {
	for _, h := range headers {
		if strings.EqualFold(strings.TrimSpace(h.Name), name) {
			return strings.TrimSpace(h.Value)
		}
	}
	return ""
}

func extractEmailAddress(header string) string {
	trimmed := strings.TrimSpace(header)
	if trimmed == "" {
		return ""
	}
	if addr, err := mail.ParseAddress(trimmed); err == nil && addr.Address != "" {
		return strings.ToLower(strings.TrimSpace(addr.Address))
	}
	if start := strings.LastIndex(trimmed, "<"); start != -1 {
		if end := strings.Index(trimmed[start:], ">"); end > 1 {
			return strings.ToLower(strings.TrimSpace(trimmed[start+1 : start+end]))
		}
	}
	return strings.ToLower(trimmed)
}

func senderMatchesAllowed(fromHeader string, allowed []string) bool {
	if len(allowed) == 0 {
		return true
	}
	addr := extractEmailAddress(fromHeader)
	if addr == "" {
		return false
	}
	for _, rule := range allowed {
		r := strings.ToLower(strings.TrimSpace(rule))
		if r == "" {
			continue
		}
		if strings.HasPrefix(r, "@") {
			if strings.HasSuffix(addr, r) {
				return true
			}
		} else if addr == r {
			return true
		}
	}
	return false
}

func resolveReceivedAt(dateHeader, internalDateMs string) string {
	if strings.TrimSpace(dateHeader) != "" {
		if parsed, err := mail.ParseDate(dateHeader); err == nil {
			return parsed.UTC().Format(time.RFC3339)
		}
	}
	if strings.TrimSpace(internalDateMs) != "" {
		if ms, err := strconv.ParseInt(strings.TrimSpace(internalDateMs), 10, 64); err == nil && ms > 0 {
			return time.UnixMilli(ms).UTC().Format(time.RFC3339)
		}
	}
	return time.Now().UTC().Format(time.RFC3339)
}

func parseSyncTimestamp(raw string) (time.Time, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if ts, err := time.Parse(layout, trimmed); err == nil {
			return ts.UTC(), true
		}
	}
	return time.Time{}, false
}

func emailExistsByGmailID(ctx context.Context, db *sql.DB, gmailMsgID string) (bool, error) {
	var one int
	err := db.QueryRowContext(ctx, `SELECT 1 FROM gmail_agent_emails WHERE gmail_message_id = ? LIMIT 1`, gmailMsgID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func insertStagedEmailTx(ctx context.Context, db *sql.DB, rec parsedEmailRecord) error {
	return transactions.WithinTx(ctx, db, func(tx *sql.Tx) error {
		now := time.Now().UTC().Format(time.RFC3339)
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO gmail_agent_emails (
				id, gmail_message_id, gmail_thread_id, from_header, forwarded_from,
				subject, received_at, snippet, body_text, processing_status, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			rec.EmailID, rec.GmailMessageID, rec.GmailThreadID, rec.FromHeader, rec.ForwardedFrom,
			rec.Subject, rec.ReceivedAt, rec.Snippet, rec.BodyText, rec.ProcessingStatus, now, now,
		); err != nil {
			return fmt.Errorf("insert email: %w", err)
		}
		for _, att := range rec.Attachments {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO gmail_agent_attachments (
					id, email_id, gmail_attachment_id, filename, mime_type, size_bytes,
					encrypted_payload, extracted_text, prep_status, prep_error, created_at
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				att.ID, rec.EmailID, att.GmailAttachmentID, att.Filename, att.MimeType, att.SizeBytes,
				att.EncryptedPayload, att.ExtractedText, att.PrepStatus, att.PrepError, now,
			); err != nil {
				return fmt.Errorf("insert attachment %s: %w", att.Filename, err)
			}
		}
		return nil
	})
}
