package ai_copilot

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/ai"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/cepa"
	"github.com/janayuv/import-manager-next/backend/services/dashboard"
	"github.com/janayuv/import-manager-next/backend/services/expense_reports"
	"github.com/janayuv/import-manager-next/backend/services/reports"
	"github.com/janayuv/import-manager-next/backend/services/rodtep"
	"github.com/janayuv/import-manager-next/backend/services/security"
)

// AIRunner abstracts the AI service calls required by the Copilot orchestrator.
type AIRunner interface {
	ExecuteToolTurn(ctx context.Context, req ai.ToolTurnRequest) (ai.ToolTurnResponse, error)
	CheckAndConsumeCopilotTurn(limit int) error
	GetSettings() (models.AISettings, error)
}

// Service implements "Ask Import Manager" — a strictly read-only, tool-calling ERP AI Copilot
// with persistent conversations, streaming events, and isolated daily turn quotas.
type Service struct {
	mu             sync.RWMutex
	db             *sql.DB
	security       *security.Service
	audit          *audit.Service
	restoreControl *connection.RestoreControl
	aiRunner       AIRunner
	dashboardSvc   *dashboard.Service
	reportsSvc     *reports.Service
	cepaSvc        *cepa.Service
	rodtepSvc      *rodtep.Service
	expenseRepSvc  *expense_reports.Service
	emitFn         func(eventName string, data any)
	nowFn          func() time.Time

	runsMu     sync.Mutex
	activeRuns map[string]context.CancelFunc
}

// ServiceDeps groups optional domain services reused by read-only Copilot tools.
type ServiceDeps struct {
	RestoreControl *connection.RestoreControl
	AIRunner       AIRunner
	Dashboard      *dashboard.Service
	Reports        *reports.Service
	CEPA           *cepa.Service
	RoDTEP         *rodtep.Service
	ExpenseReports *expense_reports.Service
}

// NewService creates a new Copilot service bound to the active DB and security context.
func NewService(db *sql.DB, sec *security.Service, aud *audit.Service, deps ServiceDeps) *Service {
	return &Service{
		db:             db,
		security:       sec,
		audit:          aud,
		restoreControl: deps.RestoreControl,
		aiRunner:       deps.AIRunner,
		dashboardSvc:   deps.Dashboard,
		reportsSvc:     deps.Reports,
		cepaSvc:        deps.CEPA,
		rodtepSvc:      deps.RoDTEP,
		expenseRepSvc:  deps.ExpenseReports,
		nowFn:          func() time.Time { return time.Now().UTC() },
		activeRuns:     make(map[string]context.CancelFunc),
	}
}

// SetDB rebinds the service to a new database handle and cancels all in-flight runs
// so no background turn writes into the previous company database.
func (s *Service) SetDB(db *sql.DB) {
	s.CancelAllRuns()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.db = db
}

// SetEventEmitter installs the Wails event callback for streaming Copilot updates.
func (s *Service) SetEventEmitter(fn func(eventName string, data any)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.emitFn = fn
}

func (s *Service) emit(eventName string, data any) {
	s.mu.RLock()
	fn := s.emitFn
	s.mu.RUnlock()
	if fn != nil {
		fn(eventName, data)
	}
}

func (s *Service) getDB() (*sql.DB, error) {
	s.mu.RLock()
	db := s.db
	s.mu.RUnlock()
	if db == nil {
		return nil, errors.New("copilot database handle is not initialized")
	}
	return db, nil
}

func (s *Service) registerRun(runID string, cancel context.CancelFunc) {
	s.runsMu.Lock()
	defer s.runsMu.Unlock()
	s.activeRuns[runID] = cancel
}

func (s *Service) unregisterRun(runID string) {
	s.runsMu.Lock()
	defer s.runsMu.Unlock()
	delete(s.activeRuns, runID)
}

// CancelRun cancels a single in-flight Copilot turn.
func (s *Service) CancelRun(runID string) bool {
	if s.security != nil {
		if _, err := s.security.RequirePermission(security.PermDataRead); err != nil {
			return false
		}
	}
	s.runsMu.Lock()
	cancel, ok := s.activeRuns[strings.TrimSpace(runID)]
	if ok {
		delete(s.activeRuns, strings.TrimSpace(runID))
	}
	s.runsMu.Unlock()
	if ok && cancel != nil {
		cancel()
		return true
	}
	return false
}

// CancelAllRuns stops every in-flight Copilot turn (used on company DB switch/shutdown).
func (s *Service) CancelAllRuns() {
	s.runsMu.Lock()
	cancels := make([]context.CancelFunc, 0, len(s.activeRuns))
	for id, fn := range s.activeRuns {
		cancels = append(cancels, fn)
		delete(s.activeRuns, id)
	}
	s.runsMu.Unlock()
	for _, fn := range cancels {
		if fn != nil {
			fn()
		}
	}
}

func (s *Service) requireReadSession() (security.SessionInfo, error) {
	if s.security == nil {
		return security.SessionInfo{UserID: "SYSTEM", Username: "System"}, nil
	}
	return s.security.RequirePermission(security.PermDataRead)
}

// ListConversations returns non-deleted Copilot conversations for the current user (pinned first, newest updated first).
func (s *Service) ListConversations() ([]models.CopilotConversation, error) {
	sess, err := s.requireReadSession()
	if err != nil {
		return nil, err
	}
	db, err := s.getDB()
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(
		`SELECT id, user_id, title, pinned, created_at, updated_at
		 FROM ai_conversations
		 WHERE user_id = ? AND deleted_at IS NULL
		 ORDER BY pinned DESC, updated_at DESC, rowid DESC
		 LIMIT 100`,
		sess.UserID,
	)
	if err != nil {
		return nil, fmt.Errorf("list copilot conversations: %w", err)
	}
	defer rows.Close()

	out := make([]models.CopilotConversation, 0)
	for rows.Next() {
		var c models.CopilotConversation
		var pinnedInt int
		if err := rows.Scan(&c.ID, &c.UserID, &c.Title, &pinnedInt, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan copilot conversation: %w", err)
		}
		c.Pinned = pinnedInt == 1
		out = append(out, c)
	}
	return out, rows.Err()
}

// GetConversationMessages loads all persisted user/assistant messages for a conversation owned by the current user.
func (s *Service) GetConversationMessages(conversationID string) ([]models.CopilotMessage, error) {
	sess, err := s.requireReadSession()
	if err != nil {
		return nil, err
	}
	convID := strings.TrimSpace(conversationID)
	if convID == "" {
		return nil, errors.New("conversationId is required")
	}
	db, err := s.getDB()
	if err != nil {
		return nil, err
	}

	var exists int
	err = db.QueryRow(
		`SELECT 1 FROM ai_conversations WHERE id = ? AND user_id = ? AND deleted_at IS NULL`,
		convID, sess.UserID,
	).Scan(&exists)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errors.New("conversation not found")
		}
		return nil, fmt.Errorf("verify conversation ownership: %w", err)
	}

	rows, err := db.Query(
		`SELECT id, conversation_id, role, content_markdown, tool_calls_json, blocks_json,
		        model_used, prompt_tokens, completion_tokens, created_at
		 FROM ai_messages
		 WHERE conversation_id = ? AND role IN ('user', 'assistant')
		 ORDER BY created_at ASC, rowid ASC
		 LIMIT 200`,
		convID,
	)
	if err != nil {
		return nil, fmt.Errorf("list copilot messages: %w", err)
	}
	defer rows.Close()

	out := make([]models.CopilotMessage, 0)
	for rows.Next() {
		var m models.CopilotMessage
		var tcJSON, blocksJSON string
		if err := rows.Scan(
			&m.ID, &m.ConversationID, &m.Role, &m.ContentMarkdown,
			&tcJSON, &blocksJSON, &m.ModelUsed,
			&m.PromptTokens, &m.CompletionTokens, &m.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan copilot message: %w", err)
		}
		m.ToolCalls = make([]models.CopilotToolTrace, 0)
		m.Blocks = make([]models.CopilotUIBlock, 0)
		if strings.TrimSpace(tcJSON) != "" {
			_ = json.Unmarshal([]byte(tcJSON), &m.ToolCalls)
		}
		if strings.TrimSpace(blocksJSON) != "" {
			_ = json.Unmarshal([]byte(blocksJSON), &m.Blocks)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// RenameConversation updates a conversation's title.
func (s *Service) RenameConversation(conversationID, title string) (models.CopilotConversation, error) {
	sess, err := s.requireReadSession()
	if err != nil {
		return models.CopilotConversation{}, err
	}
	if s.restoreControl != nil && s.restoreControl.IsRestoring() {
		return models.CopilotConversation{}, errors.New("database maintenance in progress; try again shortly")
	}
	convID := strings.TrimSpace(conversationID)
	cleanTitle := strings.TrimSpace(title)
	if convID == "" || cleanTitle == "" {
		return models.CopilotConversation{}, errors.New("conversationId and title are required")
	}
	if len([]rune(cleanTitle)) > 100 {
		cleanTitle = string([]rune(cleanTitle)[:100])
	}
	db, err := s.getDB()
	if err != nil {
		return models.CopilotConversation{}, err
	}
	nowStr := s.nowFn().UTC().Format("2006-01-02T15:04:05Z")
	res, err := db.Exec(
		`UPDATE ai_conversations SET title = ?, updated_at = ? WHERE id = ? AND user_id = ? AND deleted_at IS NULL`,
		cleanTitle, nowStr, convID, sess.UserID,
	)
	if err != nil {
		return models.CopilotConversation{}, fmt.Errorf("rename conversation: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return models.CopilotConversation{}, errors.New("conversation not found")
	}
	return s.getConversationByID(db, convID, sess.UserID)
}

// TogglePinConversation pins or unpins a conversation for the current user.
func (s *Service) TogglePinConversation(conversationID string, pinned bool) (models.CopilotConversation, error) {
	sess, err := s.requireReadSession()
	if err != nil {
		return models.CopilotConversation{}, err
	}
	if s.restoreControl != nil && s.restoreControl.IsRestoring() {
		return models.CopilotConversation{}, errors.New("database maintenance in progress; try again shortly")
	}
	convID := strings.TrimSpace(conversationID)
	if convID == "" {
		return models.CopilotConversation{}, errors.New("conversationId is required")
	}
	db, err := s.getDB()
	if err != nil {
		return models.CopilotConversation{}, err
	}
	pVal := 0
	if pinned {
		pVal = 1
	}
	nowStr := s.nowFn().UTC().Format("2006-01-02T15:04:05Z")
	res, err := db.Exec(
		`UPDATE ai_conversations SET pinned = ?, updated_at = ? WHERE id = ? AND user_id = ? AND deleted_at IS NULL`,
		pVal, nowStr, convID, sess.UserID,
	)
	if err != nil {
		return models.CopilotConversation{}, fmt.Errorf("toggle pin conversation: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return models.CopilotConversation{}, errors.New("conversation not found")
	}
	return s.getConversationByID(db, convID, sess.UserID)
}

// DeleteConversation soft-deletes a conversation belonging to the current user.
func (s *Service) DeleteConversation(conversationID string) error {
	sess, err := s.requireReadSession()
	if err != nil {
		return err
	}
	if s.restoreControl != nil && s.restoreControl.IsRestoring() {
		return errors.New("database maintenance in progress; try again shortly")
	}
	convID := strings.TrimSpace(conversationID)
	if convID == "" {
		return errors.New("conversationId is required")
	}
	db, err := s.getDB()
	if err != nil {
		return err
	}
	nowStr := s.nowFn().UTC().Format("2006-01-02T15:04:05Z")
	res, err := db.Exec(
		`UPDATE ai_conversations SET deleted_at = ?, updated_at = ? WHERE id = ? AND user_id = ? AND deleted_at IS NULL`,
		nowStr, nowStr, convID, sess.UserID,
	)
	if err != nil {
		return fmt.Errorf("delete conversation: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("conversation not found")
	}
	if s.audit != nil {
		_ = s.audit.RecordUserActivity(sess.UserID, "copilot.conversation.delete", "ai_conversations", convID, "SUCCESS", "INFO", nil)
	}
	return nil
}

func (s *Service) getConversationByID(db *sql.DB, convID, userID string) (models.CopilotConversation, error) {
	var c models.CopilotConversation
	var pinnedInt int
	err := db.QueryRow(
		`SELECT id, user_id, title, pinned, created_at, updated_at
		 FROM ai_conversations
		 WHERE id = ? AND user_id = ? AND deleted_at IS NULL`,
		convID, userID,
	).Scan(&c.ID, &c.UserID, &c.Title, &pinnedInt, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		return models.CopilotConversation{}, err
	}
	c.Pinned = pinnedInt == 1
	return c, nil
}

func (s *Service) ensureConversation(db *sql.DB, convID, userID, firstMessage string) (models.CopilotConversation, bool, error) {
	cleanID := strings.TrimSpace(convID)
	if cleanID != "" {
		c, err := s.getConversationByID(db, cleanID, userID)
		if err == nil {
			return c, false, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return models.CopilotConversation{}, false, err
		}
	}
	newID := "aic_" + uuid.NewString()
	title := deriveConversationTitle(firstMessage)
	nowStr := s.nowFn().UTC().Format("2006-01-02T15:04:05Z")
	_, err := db.Exec(
		`INSERT INTO ai_conversations (id, user_id, title, pinned, created_at, updated_at)
		 VALUES (?, ?, ?, 0, ?, ?)`,
		newID, userID, title, nowStr, nowStr,
	)
	if err != nil {
		return models.CopilotConversation{}, false, fmt.Errorf("create conversation: %w", err)
	}
	return models.CopilotConversation{
		ID:        newID,
		UserID:    userID,
		Title:     title,
		Pinned:    false,
		CreatedAt: nowStr,
		UpdatedAt: nowStr,
	}, true, nil
}

func deriveConversationTitle(msg string) string {
	s := strings.Join(strings.Fields(strings.TrimSpace(msg)), " ")
	if s == "" {
		return "New Conversation"
	}
	r := []rune(s)
	if len(r) > 56 {
		return string(r[:56]) + "..."
	}
	return s
}
