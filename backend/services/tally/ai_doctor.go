package tally

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/ai"
	"github.com/janayuv/import-manager-next/backend/services/security"
)

var (
	reLineError = regexp.MustCompile(`(?is)<LINEERROR>(.*?)</LINEERROR>`)
	reErrorsCnt = regexp.MustCompile(`(?is)<ERRORS>\s*(\d+)\s*</ERRORS>`)
	reAltered   = regexp.MustCompile(`(?is)<ALTERED>\s*(\d+)\s*</ALTERED>`)
)

func deterministicDiagnoseTallyError(status, errMsg, respXML, lockDate string) models.TallyAIDiagnosisResult {
	var lineErrors []string
	for _, m := range reLineError.FindAllStringSubmatch(respXML, -1) {
		if len(m) > 1 {
			if t := strings.TrimSpace(m[1]); t != "" {
				lineErrors = append(lineErrors, t)
			}
		}
	}
	combined := strings.ToLower(strings.TrimSpace(errMsg + " " + strings.Join(lineErrors, " ")))
	detailPrefix := strings.TrimSpace(strings.Join(lineErrors, "; "))
	if detailPrefix == "" {
		detailPrefix = strings.TrimSpace(errMsg)
	}

	res := models.TallyAIDiagnosisResult{
		Status:            status,
		SourceEngine:      "DETERMINISTIC",
		RecommendedAction: "REVIEW_XML",
	}

	switch {
	case strings.EqualFold(status, "INCIDENT") || reAltered.MatchString(respXML) && strings.Contains(combined, "altered"):
		res.RootCause = "Tally Prime reported an ALTERED voucher incident"
		res.Explanation = "Instead of creating a new voucher, Tally altered an existing voucher. Pushing further is locked to protect accounting integrity."
		res.RecommendedAction = "VERIFY_IN_TALLY"
		res.ActionSteps = []string{
			"Open Tally Prime and inspect the voucher by Remote ID / Reference Number.",
			"Run 'Verify in Tally' from the audit log.",
			"If the voucher is confirmed absent or corrected, use 'Reset Push Lock' with a reason.",
		}
	case strings.EqualFold(status, "UNKNOWN"):
		res.RootCause = "Interrupted or unconfirmed Tally response"
		res.Explanation = "The request left Import Manager, but no definitive confirmation came back from Tally Prime."
		res.RecommendedAction = "VERIFY_IN_TALLY"
		res.ActionSteps = []string{
			"Ensure Tally Prime is open with the configured company loaded.",
			"Click 'Verify in Tally' to check whether the voucher was created by Remote ID.",
			"Do NOT re-push manually before verifying.",
		}
	case strings.Contains(combined, "does not exist") || strings.Contains(combined, "ledger") && strings.Contains(combined, "not found"):
		res.RootCause = "Missing or mismatched Tally ledger / voucher type"
		res.Explanation = fmt.Sprintf("Tally rejected the voucher because a referenced master does not exist: %s", detailPrefix)
		res.RecommendedAction = "SYNC_MASTERS"
		res.ActionSteps = []string{
			"Confirm the exact ledger/voucher type name exists in Tally Prime.",
			"Go to Tally Name Mapping and click 'Sync from Tally'.",
			"Update any mismatched mapping and re-run Pre-Flight Safety Checks.",
		}
	case strings.Contains(combined, "date") && (strings.Contains(combined, "below") || strings.Contains(combined, "period") || strings.Contains(combined, "lock") || strings.Contains(combined, "books")):
		res.RootCause = "Voucher date outside Tally books period or lock date"
		extra := ""
		if strings.TrimSpace(lockDate) != "" {
			extra = fmt.Sprintf(" (configured lock date: %s)", lockDate)
		}
		res.Explanation = fmt.Sprintf("Tally rejected the voucher date%s: %s", extra, detailPrefix)
		res.RecommendedAction = "CHECK_LOCK_DATE"
		res.ActionSteps = []string{
			"Verify the active Tally company's Books Beginning From and current period (Alt+F2).",
			"Check Tally Lock Date in Tally Name Mapping.",
			"Adjust the voucher date inside the open financial year before retrying.",
		}
	case strings.Contains(combined, "connection refused") || strings.Contains(combined, "timeout") || strings.Contains(combined, "unreachable") || strings.Contains(combined, "eof"):
		res.RootCause = "Tally Prime HTTP server unreachable"
		res.Explanation = fmt.Sprintf("Could not communicate with Tally Prime XML server: %s", detailPrefix)
		res.RecommendedAction = "CHECK_TALLY_CONNECTION"
		res.ActionSteps = []string{
			"Confirm Tally Prime is running and ODBC/HTTP server is enabled on the configured port (default 9000).",
			"Click 'Test Connection' in Tally Name Mapping.",
			"Verify Windows Firewall or Server URL allows local loopback access.",
		}
	case strings.Contains(combined, "bill") || strings.Contains(combined, "allocation") || strings.Contains(combined, "reference"):
		res.RootCause = "Bill-wise allocation mismatch"
		res.Explanation = fmt.Sprintf("Tally rejected the bill-by-bill reference allocation: %s", detailPrefix)
		res.RecommendedAction = "OPEN_MAPPING"
		res.ActionSteps = []string{
			"Check whether 'Maintain balances bill-by-bill' is enabled on the party ledger in Tally.",
			"Confirm Ref Type (New Ref vs Agst Ref) matches pending bills in Tally.",
			"Re-run Safety Checks after updating mapping or overriding the bill reference.",
		}
	default:
		res.RootCause = "Tally Prime rejected the voucher"
		if detailPrefix != "" {
			res.Explanation = detailPrefix
		} else {
			res.Explanation = "Inspect the Tally request/response XML payload for validation errors."
		}
		res.ActionSteps = []string{
			"Review the LINEERROR details in the response XML.",
			"Sync masters from Tally Prime if any ledger/voucher type changed recently.",
			"Fix the issue in Import Manager and re-run Pre-Flight Safety Checks.",
		}
	}
	return res
}

type rawAIDoctorResponse struct {
	RootCause         string   `json:"rootCause"`
	Explanation       string   `json:"explanation"`
	RecommendedAction string   `json:"recommendedAction"`
	ActionSteps       []string `json:"actionSteps"`
}

// DiagnoseLogError analyzes a FAILED, INCIDENT, or UNKNOWN Tally push log deterministically
// and optionally enriches the explanation using the task-routed LLM.
func (s *Service) DiagnoseLogError(logKind, logID string) (models.TallyAIDiagnosisResult, error) {
	s.mu.Lock()
	if s.switching {
		s.mu.Unlock()
		return models.TallyAIDiagnosisResult{}, errWaitingForCompanySwitch
	}
	sess, err := s.requirePerm(security.PermDataRead)
	if err != nil {
		s.mu.Unlock()
		return models.TallyAIDiagnosisResult{}, err
	}
	db := s.db
	if db == nil {
		s.mu.Unlock()
		return models.TallyAIDiagnosisResult{}, errors.New("database is not initialized")
	}

	kind := strings.ToUpper(strings.TrimSpace(logKind))
	id := strings.TrimSpace(logID)
	if id == "" {
		s.mu.Unlock()
		return models.TallyAIDiagnosisResult{}, errors.New("logId is required")
	}

	var status, errMsg, respXML, reqXML string
	switch kind {
	case "EXPENSE":
		err = db.QueryRow(`
			SELECT status, COALESCE(error_message, ''), COALESCE(response_xml, ''), COALESCE(request_xml, '')
			FROM tally_expense_logs WHERE id = ?`, id,
		).Scan(&status, &errMsg, &respXML, &reqXML)
	case "SHIPMENT", "":
		kind = "SHIPMENT"
		err = db.QueryRow(`
			SELECT status, COALESCE(error_message, ''), COALESCE(response_xml, ''), COALESCE(request_xml, '')
			FROM tally_voucher_logs WHERE id = ?`, id,
		).Scan(&status, &errMsg, &respXML, &reqXML)
	default:
		s.mu.Unlock()
		return models.TallyAIDiagnosisResult{}, fmt.Errorf("invalid logKind %q (expected SHIPMENT or EXPENSE)", logKind)
	}
	if err != nil {
		s.mu.Unlock()
		return models.TallyAIDiagnosisResult{}, fmt.Errorf("load tally %s log %q: %w", strings.ToLower(kind), id, err)
	}

	settings, _ := loadTallySettings(db)
	aiRunner := s.aiRunner
	// Release s.mu before any external LLM call so other Tally screens never freeze.
	s.mu.Unlock()

	diag := deterministicDiagnoseTallyError(status, errMsg, respXML, settings.TallyLockDate)
	diag.LogKind = kind
	diag.LogID = id
	if aiRunner != nil {
		ctxPayload := fmt.Sprintf("Status: %s\nError: %s\nLockDate: %s\nResponse XML:\n%s\nRequest XML (excerpt):\n%s",
			status,
			errMsg,
			settings.TallyLockDate,
			ai.WrapUntrustedData("UNTRUSTED_TALLY_XML", respXML, 2500),
			ai.WrapUntrustedData("UNTRUSTED_TALLY_REQ", reqXML, 1500),
		)
		sysPrompt := "You are a Tally Prime XML integration troubleshooter. " +
			"Return ONLY valid JSON: {\"rootCause\":string,\"explanation\":string,\"recommendedAction\":\"SYNC_MASTERS|OPEN_MAPPING|CHECK_LOCK_DATE|VERIFY_IN_TALLY|RESET_PUSH_LOCK|CHECK_TALLY_CONNECTION|REVIEW_XML\",\"actionSteps\":[string]}. " +
			"Provide 2-4 concise, safe remediation steps. Never suggest bypassing locks blindly." +
			ai.UntrustedDataGuardrailInstruction()

		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		rawResp, modelUsed, aiErr := aiRunner.CompleteTextForTask(ctx, sess.UserID, "tally_error_doctor", ai.TaskTallyAudit, sysPrompt, ctxPayload, 768)
		cancel()

		if aiErr == nil && strings.TrimSpace(rawResp) != "" {
			var parsed rawAIDoctorResponse
			if uErr := json.Unmarshal([]byte(extractTallyJSONPayload(rawResp)), &parsed); uErr == nil && strings.TrimSpace(parsed.RootCause) != "" {
				diag.RootCause = strings.TrimSpace(parsed.RootCause)
				if strings.TrimSpace(parsed.Explanation) != "" {
					diag.Explanation = strings.TrimSpace(parsed.Explanation)
				}
				switch strings.ToUpper(strings.TrimSpace(parsed.RecommendedAction)) {
				case "SYNC_MASTERS", "OPEN_MAPPING", "CHECK_LOCK_DATE", "VERIFY_IN_TALLY", "RESET_PUSH_LOCK", "CHECK_TALLY_CONNECTION", "REVIEW_XML":
					diag.RecommendedAction = strings.ToUpper(strings.TrimSpace(parsed.RecommendedAction))
				}
				var cleanSteps []string
				for _, step := range parsed.ActionSteps {
					if st := strings.TrimSpace(step); st != "" {
						cleanSteps = append(cleanSteps, st)
					}
				}
				if len(cleanSteps) > 0 {
					diag.ActionSteps = cleanSteps
				}
				diag.SourceEngine = "AI"
				diag.ModelUsed = modelUsed
			}
		}
	}

	return diag, nil
}
