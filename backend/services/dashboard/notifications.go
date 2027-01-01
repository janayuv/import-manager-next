package dashboard

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/security"
)

// GetNotificationFeed aggregates live permission-filtered ERP action alerts across modules.
// It relies on RequirePermission (non-mutating session Peek) so background refreshes never reset idle timeout.
func (s *Service) GetNotificationFeed() (models.NotificationFeed, error) {
	sess, err := s.sec.RequirePermission(security.PermDataRead)
	if err != nil {
		return models.NotificationFeed{}, err
	}
	if s.db == nil {
		return models.NotificationFeed{}, fmt.Errorf("database is not initialized")
	}

	permSet := make(map[string]bool, len(sess.Permissions))
	for _, p := range sess.Permissions {
		permSet[p] = true
	}
	hasPerm := func(p string) bool { return permSet[p] }

	nowLocal := time.Now()
	localToday := nowLocal.Format("2006-01-02")
	plus7 := nowLocal.AddDate(0, 0, 7).Format("2006-01-02")
	plus30 := nowLocal.AddDate(0, 0, 30).Format("2006-01-02")

	items := make([]models.NotificationFeedItem, 0, 12)

	// 1. Overdue ETAs (shipments)
	if overdueCount, oldestETA := s.queryOverdueETAs(localToday); overdueCount > 0 {
		daysOld := daysBetweenLocalDates(oldestETA, localToday)
		sub := fmt.Sprintf("%d active consignment%s past ETA", overdueCount, pluralSuffix(overdueCount))
		if daysOld > 0 {
			sub += fmt.Sprintf(" · oldest %dd overdue", daysOld)
		}
		items = append(items, models.NotificationFeedItem{
			ID:               "OVERDUE_ETA",
			Category:         "shipments",
			Severity:         "critical",
			Title:            "Shipments Past ETA",
			Subtitle:         sub,
			Count:            overdueCount,
			NavigationTarget: "/transit-shipments",
			Fingerprint:      fmt.Sprintf("OVERDUE_ETA:%d:%s", overdueCount, oldestETA),
			UpdatedAt:        oldestETA,
		})
	}

	// 2. Overdue Open Cover Insurance (insurance)
	if insCount, insDays, latestSent := s.queryOverdueInsurance(localToday); insCount > 0 {
		items = append(items, models.NotificationFeedItem{
			ID:               "INSURANCE_POLICY_OVERDUE",
			Category:         "insurance",
			Severity:         "critical",
			Title:            "Overdue Marine Insurance Policies",
			Subtitle:         fmt.Sprintf("%d shipment%s awaiting Open Cover policy no. (>%dd)", insCount, pluralSuffix(insCount), insDays),
			Count:            insCount,
			NavigationTarget: "/shipments?insuranceFilter=overdue",
			Fingerprint:      fmt.Sprintf("INSURANCE_OVERDUE:%d:%s", insCount, latestSent),
			UpdatedAt:        latestSent,
		})
	}

	// 3. Tally Prime Failures / Incidents / Unverified (tally)
	if vCount, vLatest := s.queryTallyVoucherIssues(); vCount > 0 {
		items = append(items, models.NotificationFeedItem{
			ID:               "TALLY_VOUCHER_ISSUE",
			Category:         "tally",
			Severity:         "critical",
			Title:            "Tally Voucher Push Issues",
			Subtitle:         fmt.Sprintf("%d BOE/invoice voucher%s failed or need verification", vCount, pluralSuffix(vCount)),
			Count:            vCount,
			NavigationTarget: "/tally-push",
			Fingerprint:      fmt.Sprintf("TALLY_VOUCHER:%d:%s", vCount, vLatest),
			UpdatedAt:        vLatest,
		})
	}
	if eCount, eLatest := s.queryTallyExpenseIssues(); eCount > 0 {
		items = append(items, models.NotificationFeedItem{
			ID:               "TALLY_EXPENSE_ISSUE",
			Category:         "tally",
			Severity:         "critical",
			Title:            "Tally Expense Push Issues",
			Subtitle:         fmt.Sprintf("%d expense voucher%s failed or need verification", eCount, pluralSuffix(eCount)),
			Count:            eCount,
			NavigationTarget: "/tally-expenses",
			Fingerprint:      fmt.Sprintf("TALLY_EXPENSE:%d:%s", eCount, eLatest),
			UpdatedAt:        eLatest,
		})
	}
	if pCount, pLatest := s.queryTallyPaymentIssues(); pCount > 0 {
		items = append(items, models.NotificationFeedItem{
			ID:               "TALLY_PAYMENT_ISSUE",
			Category:         "tally",
			Severity:         "critical",
			Title:            "Tally Payment Push Issues",
			Subtitle:         fmt.Sprintf("%d payment voucher%s failed or need verification", pCount, pluralSuffix(pCount)),
			Count:            pCount,
			NavigationTarget: "/payments",
			Fingerprint:      fmt.Sprintf("TALLY_PAYMENT:%d:%s", pCount, pLatest),
			UpdatedAt:        pLatest,
		})
	}

	// 4. Pending Email AI Proposals (gmail)
	if gCount, gLatest := s.queryPendingGmailProposals(); gCount > 0 {
		sev := "info"
		if gCount >= 5 {
			sev = "warning"
		}
		items = append(items, models.NotificationFeedItem{
			ID:               "GMAIL_PENDING_PROPOSALS",
			Category:         "gmail",
			Severity:         sev,
			Title:            "Email AI Proposals Ready",
			Subtitle:         fmt.Sprintf("%d staged email proposal%s awaiting review", gCount, pluralSuffix(gCount)),
			Count:            gCount,
			NavigationTarget: "/gmail-agent",
			Fingerprint:      fmt.Sprintf("GMAIL_PENDING:%d:%s", gCount, gLatest),
			UpdatedAt:        gLatest,
		})
	}

	// 5. Expiring RoDTEP Scrips within 30 days (rodtep)
	if rCount, minExpiry, netAvailPaise := s.queryExpiringRoDTEPScrips(localToday, plus30); rCount > 0 {
		sev := "warning"
		if minExpiry != "" && minExpiry <= plus7 {
			sev = "critical"
		}
		sub := fmt.Sprintf("%d active scrip%s expiring by %s", rCount, pluralSuffix(rCount), minExpiry)
		if netAvailPaise > 0 {
			sub += fmt.Sprintf(" (₹%.2fL net avail)", float64(netAvailPaise)/10000000.0)
		}
		items = append(items, models.NotificationFeedItem{
			ID:               "RODTEP_EXPIRING_SOON",
			Category:         "rodtep",
			Severity:         sev,
			Title:            "RoDTEP Scrips Expiring Soon",
			Subtitle:         sub,
			Count:            rCount,
			NavigationTarget: "/rodtep",
			Fingerprint:      fmt.Sprintf("RODTEP_EXPIRING:%d:%s:%d", rCount, minExpiry, netAvailPaise),
			UpdatedAt:        minExpiry,
		})
	}

	// 6. Customs & Clearance Gaps (customs)
	if missingBOE := s.queryMissingBOECount(); missingBOE > 0 {
		target := "/boe"
		if hasPerm(security.PermDataWrite) {
			target = "/boe-entry"
		}
		items = append(items, models.NotificationFeedItem{
			ID:               "MISSING_BOE",
			Category:         "customs",
			Severity:         "warning",
			Title:            "Shipments Missing BOE Calculation",
			Subtitle:         fmt.Sprintf("%d active shipment%s without a Bill of Entry calculation", missingBOE, pluralSuffix(missingBOE)),
			Count:            missingBOE,
			NavigationTarget: target,
			Fingerprint:      fmt.Sprintf("MISSING_BOE:%d:%s", missingBOE, target),
		})
	}
	if missingExp := s.queryDeliveredMissingExpenseCount(); missingExp > 0 {
		items = append(items, models.NotificationFeedItem{
			ID:               "DELIVERED_MISSING_EXPENSE",
			Category:         "customs",
			Severity:         "warning",
			Title:            "Delivered Shipments Missing Expenses",
			Subtitle:         fmt.Sprintf("%d delivered shipment%s with no recorded expense bills", missingExp, pluralSuffix(missingExp)),
			Count:            missingExp,
			NavigationTarget: "/expenses",
			Fingerprint:      fmt.Sprintf("MISSING_EXPENSE:%d", missingExp),
		})
	}

	// 7. Backup Health (backup, gated on backup.create)
	if hasPerm(security.PermBackupCreate) {
		if bItem, ok := s.queryBackupHealthItem(); ok {
			items = append(items, bItem)
		}
	}

	// 8. Workflow SLA Breaches & Stability Alerts (operations, permission-gated)
	if hasPerm(security.PermAutomationOpsCenter) {
		if slaCount := s.querySLABreachCount(); slaCount > 0 {
			items = append(items, models.NotificationFeedItem{
				ID:               "SLA_BREACH",
				Category:         "operations",
				Severity:         "critical",
				Title:            "Workflow SLA Breaches",
				Subtitle:         fmt.Sprintf("%d open exception%s exceeded SLA deadline", slaCount, pluralSuffix(slaCount)),
				Count:            slaCount,
				NavigationTarget: "/admin/operations-center",
				Fingerprint:      fmt.Sprintf("SLA_BREACH:%d", slaCount),
			})
		}
	}
	if hasPerm(security.PermAutomationView) {
		canAck := hasPerm(security.PermAutomationMutate) || hasPerm(security.PermAutomationOpsCenter)
		opAlerts := s.queryOperationalAlertItems(canAck)
		items = append(items, opAlerts...)
	}

	// Stable sort: critical -> warning -> info
	sort.SliceStable(items, func(i, j int) bool {
		return severityRank(items[i].Severity) < severityRank(items[j].Severity)
	})

	criticalCount := 0
	for _, it := range items {
		if it.Severity == "critical" {
			criticalCount++
		}
	}

	return models.NotificationFeed{
		GeneratedAt:   time.Now().UTC().Format(time.RFC3339),
		CriticalCount: criticalCount,
		TotalCount:    len(items),
		Items:         items,
	}, nil
}

func severityRank(sev string) int {
	switch strings.ToLower(strings.TrimSpace(sev)) {
	case "critical":
		return 0
	case "warning":
		return 1
	default:
		return 2
	}
}

func pluralSuffix(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func (s *Service) queryOverdueETAs(localToday string) (int, string) {
	var cnt int
	var oldest string
	_ = s.db.QueryRow(`
		SELECT COUNT(*), COALESCE(MIN(substr(TRIM(s.eta), 1, 10)), '')
		FROM shipments s
		WHERE s.deleted_at IS NULL
		  AND LOWER(COALESCE(s.status,'docs-rcvd')) IN ('docs-rcvd','docu-received','in-transit')
		  AND TRIM(COALESCE(s.date_of_delivery,'')) = ''
		  AND TRIM(COALESCE(s.factory_delivery_date,'')) = ''
		  AND TRIM(COALESCE(s.vessel_discharge_date,'')) = ''
		  AND TRIM(COALESCE(s.customs_ooc_date,'')) = ''
		  AND TRIM(COALESCE(s.eta,'')) != ''
		  AND substr(TRIM(s.eta), 1, 10) < ?`,
		localToday,
	).Scan(&cnt, &oldest)
	return cnt, oldest
}

func (s *Service) queryOverdueInsurance(localToday string) (int, int, string) {
	reminderDays := 7
	var insCfgRaw string
	if err := s.db.QueryRow(`SELECT value FROM app_settings WHERE key = 'open_cover_insurance_config'`).Scan(&insCfgRaw); err == nil {
		var insCfg struct {
			PolicyReminderDays int `json:"policyReminderDays"`
		}
		if json.Unmarshal([]byte(insCfgRaw), &insCfg) == nil && insCfg.PolicyReminderDays >= 1 {
			reminderDays = insCfg.PolicyReminderDays
		}
	}
	var cnt int
	var latestSent string
	_ = s.db.QueryRow(`
		SELECT COUNT(*), COALESCE(MAX(sii.email_sent_at), '')
		FROM shipment_insurance_intimations sii
		JOIN shipments s ON s.id = sii.shipment_id AND s.deleted_at IS NULL
		WHERE sii.decision = 'APPLY'
		  AND TRIM(COALESCE(sii.email_sent_at, '')) != ''
		  AND TRIM(COALESCE(sii.policy_number, '')) = ''
		  AND CAST(julianday(?) - julianday(substr(sii.email_sent_at, 1, 10)) AS INTEGER) >= ?`,
		localToday, reminderDays,
	).Scan(&cnt, &latestSent)
	return cnt, reminderDays, latestSent
}

func (s *Service) queryTallyVoucherIssues() (int, string) {
	var cnt int
	var latest string
	_ = s.db.QueryRow(`
		WITH ranked AS (
			SELECT tvl.status, COALESCE(tvl.pushed_at, '') AS pushed_at,
			       ROW_NUMBER() OVER (
			           PARTITION BY tvl.shipment_id, tvl.entry_kind
			           ORDER BY CASE
			               WHEN tvl.status IN ('PUSHING','PUSHED','UNKNOWN','INCIDENT','MANUAL_DONE') THEN 0
			               WHEN tvl.status = 'XML_EXPORTED' THEN 1
			               ELSE 2
			           END ASC,
			           tvl.pushed_at DESC, tvl.rowid DESC
			       ) AS rn
			FROM tally_voucher_logs tvl
			JOIN shipments s ON s.id = tvl.shipment_id AND s.deleted_at IS NULL AND LOWER(COALESCE(s.status,'')) != 'cancelled'
		)
		SELECT COUNT(*), COALESCE(MAX(pushed_at), '')
		FROM ranked
		WHERE rn = 1 AND status IN ('FAILED', 'INCIDENT', 'UNKNOWN')`,
	).Scan(&cnt, &latest)
	return cnt, latest
}

func (s *Service) queryTallyExpenseIssues() (int, string) {
	var cnt int
	var latest string
	_ = s.db.QueryRow(`
		WITH ranked AS (
			SELECT tel.status, COALESCE(tel.pushed_at, '') AS pushed_at,
			       ROW_NUMBER() OVER (
			           PARTITION BY tel.expense_invoice_id, tel.entry_kind
			           ORDER BY CASE
			               WHEN tel.status IN ('PUSHING','PUSHED','UNKNOWN','INCIDENT','MANUAL_DONE') THEN 0
			               WHEN tel.status = 'XML_EXPORTED' THEN 1
			               ELSE 2
			           END ASC,
			           tel.pushed_at DESC, tel.rowid DESC
			       ) AS rn
			FROM tally_expense_logs tel
			JOIN expense_invoices ei ON ei.id = tel.expense_invoice_id AND ei.deleted_at IS NULL
		)
		SELECT COUNT(*), COALESCE(MAX(pushed_at), '')
		FROM ranked
		WHERE rn = 1 AND status IN ('FAILED', 'INCIDENT', 'UNKNOWN')`,
	).Scan(&cnt, &latest)
	return cnt, latest
}

func (s *Service) queryTallyPaymentIssues() (int, string) {
	var cnt int
	var latest string
	_ = s.db.QueryRow(`
		WITH ranked AS (
			SELECT tpl.status, COALESCE(tpl.pushed_at, '') AS pushed_at,
			       ROW_NUMBER() OVER (
			           PARTITION BY tpl.payment_id
			           ORDER BY CASE
			               WHEN tpl.status IN ('PUSHING','PUSHED','UNKNOWN','INCIDENT','MANUAL_DONE') THEN 0
			               WHEN tpl.status = 'XML_EXPORTED' THEN 1
			               ELSE 2
			           END ASC,
			           tpl.pushed_at DESC, tpl.rowid DESC
			       ) AS rn
			FROM tally_payment_logs tpl
			JOIN payments p ON p.id = tpl.payment_id AND p.deleted_at IS NULL AND UPPER(COALESCE(p.status,'')) != 'CANCELLED'
		)
		SELECT COUNT(*), COALESCE(MAX(pushed_at), '')
		FROM ranked
		WHERE rn = 1 AND status IN ('FAILED', 'INCIDENT', 'UNKNOWN')`,
	).Scan(&cnt, &latest)
	return cnt, latest
}

func (s *Service) queryPendingGmailProposals() (int, string) {
	var cnt int
	var latest string
	_ = s.db.QueryRow(`
		SELECT COUNT(*), COALESCE(MAX(updated_at), '')
		FROM gmail_agent_proposals
		WHERE approval_status IN ('PENDING_REVIEW', 'NEEDS_MASTER_DATA')`,
	).Scan(&cnt, &latest)
	return cnt, latest
}

func (s *Service) queryExpiringRoDTEPScrips(localToday, plus30 string) (int, string, int64) {
	var cnt int
	var minExpiry string
	var netAvailPaise int64
	_ = s.db.QueryRow(`
		SELECT COUNT(*),
		       COALESCE(MIN(substr(TRIM(expiry_date), 1, 10)), ''),
		       COALESCE(SUM(CASE WHEN confirmed_balance_paise > pending_allocated_paise THEN confirmed_balance_paise - pending_allocated_paise ELSE 0 END), 0)
		FROM rodtep_scrips
		WHERE deleted_at IS NULL
		  AND status = 'ACTIVE'
		  AND confirmed_balance_paise > 0
		  AND substr(TRIM(COALESCE(expiry_date, '')), 1, 10) >= ?
		  AND substr(TRIM(COALESCE(expiry_date, '')), 1, 10) <= ?`,
		localToday, plus30,
	).Scan(&cnt, &minExpiry, &netAvailPaise)
	return cnt, minExpiry, netAvailPaise
}

func (s *Service) queryMissingBOECount() int {
	var cnt int
	_ = s.db.QueryRow(`
		SELECT COUNT(*)
		FROM shipments s
		WHERE s.deleted_at IS NULL
		  AND LOWER(COALESCE(s.status, '')) != 'cancelled'
		  AND NOT EXISTS (
		      SELECT 1 FROM boe_calculations bc
		      WHERE bc.shipment_id = s.id AND bc.deleted_at IS NULL
		  )`,
	).Scan(&cnt)
	return cnt
}

func (s *Service) queryDeliveredMissingExpenseCount() int {
	var cnt int
	_ = s.db.QueryRow(`
		SELECT COUNT(*)
		FROM shipments s
		WHERE s.deleted_at IS NULL
		  AND LOWER(COALESCE(s.status, '')) != 'cancelled'
		  AND (
		      LOWER(COALESCE(s.status, '')) IN ('delivered', 'completed', 'finalized', 'closed')
		      OR TRIM(COALESCE(s.factory_delivery_date, '')) != ''
		      OR TRIM(COALESCE(s.date_of_delivery, '')) != ''
		  )
		  AND NOT EXISTS (
		      SELECT 1 FROM expense_invoices ei
		      WHERE ei.shipment_id = s.id AND ei.deleted_at IS NULL
		  )`,
	).Scan(&cnt)
	return cnt
}

func (s *Service) queryBackupHealthItem() (models.NotificationFeedItem, bool) {
	var verified int
	if err := s.db.QueryRow(`
		SELECT COALESCE(SUM(CASE WHEN status = 'completed' THEN 1 ELSE 0 END), 0)
		FROM backups`,
	).Scan(&verified); err != nil {
		return models.NotificationFeedItem{}, false
	}

	if verified == 0 {
		return models.NotificationFeedItem{
			ID:               "BACKUP_HEALTH",
			Category:         "backup",
			Severity:         "critical",
			Title:            "Database Backup Required",
			Subtitle:         "No verified encrypted backups exist yet",
			Count:            1,
			NavigationTarget: "/database",
			Fingerprint:      "BACKUP:CRITICAL:0",
		}, true
	}

	var lastCreated, lastStatus, lastCloudStatus string
	_ = s.db.QueryRow(`
		SELECT COALESCE(created_at, ''), COALESCE(status, ''), COALESCE(cloud_status, '')
		FROM backups ORDER BY id DESC LIMIT 1`,
	).Scan(&lastCreated, &lastStatus, &lastCloudStatus)

	var hoursSinceLast float64
	if t, err := parseNotificationBackupTimestamp(lastCreated); err == nil {
		hoursSinceLast = math.Round(time.Since(t).Hours()*10) / 10.0
	}

	var failingSchedules int
	_ = s.db.QueryRow(`
		SELECT COUNT(*) FROM backup_schedules
		WHERE enabled = 1 AND last_status IN ('failed', 'partial')`,
	).Scan(&failingSchedules)

	var reason string
	switch {
	case lastStatus == "failed":
		reason = "Most recent database backup failed"
	case lastCloudStatus == "failed":
		reason = "Latest backup's Google Drive cloud upload failed"
	case failingSchedules > 0:
		reason = fmt.Sprintf("%d automated backup schedule%s reported an error", failingSchedules, pluralSuffix(failingSchedules))
	case hoursSinceLast > 48.0:
		reason = fmt.Sprintf("Last verified backup completed %.1fh ago (>48h)", hoursSinceLast)
	default:
		return models.NotificationFeedItem{}, false
	}

	return models.NotificationFeedItem{
		ID:               "BACKUP_HEALTH",
		Category:         "backup",
		Severity:         "warning",
		Title:            "Backup Health Warning",
		Subtitle:         reason,
		Count:            1,
		NavigationTarget: "/database",
		Fingerprint:      fmt.Sprintf("BACKUP:WARN:%s:%s:%s:%d:%.0f", lastCreated, lastStatus, lastCloudStatus, failingSchedules, hoursSinceLast),
		UpdatedAt:        lastCreated,
	}, true
}

func parseNotificationBackupTimestamp(raw string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.UTC(), nil
	}
	if t, err := time.Parse("2006-01-02 15:04:05", raw); err == nil {
		return t.UTC(), nil
	}
	return time.Time{}, fmt.Errorf("unrecognized timestamp %q", raw)
}

func (s *Service) querySLABreachCount() int {
	var cnt int
	_ = s.db.QueryRow(`
		SELECT COUNT(*) FROM exception_cases
		WHERE UPPER(status) IN ('OPEN', 'IN_PROGRESS') AND UPPER(sla_status) = 'BREACHED'`,
	).Scan(&cnt)
	return cnt
}

func (s *Service) queryOperationalAlertItems(canAck bool) []models.NotificationFeedItem {
	rows, err := s.db.Query(`
		SELECT id, COALESCE(alert_type, ''), COALESCE(severity, 'warning'),
		       COALESCE(message, ''), COALESCE(created_at, '')
		FROM automation_stability_alert
		WHERE acknowledged = 0
		ORDER BY datetime(created_at) DESC, rowid DESC
		LIMIT 10`,
	)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var out []models.NotificationFeedItem
	for rows.Next() {
		var id, alertType, sev, msg, createdAt string
		if scanErr := rows.Scan(&id, &alertType, &sev, &msg, &createdAt); scanErr != nil {
			continue
		}
		out = append(out, models.NotificationFeedItem{
			ID:               "OP_ALERT:" + id,
			Category:         "operations",
			Severity:         normalizeFeedSeverity(sev),
			Title:            formatOperationalAlertTitle(alertType),
			Subtitle:         msg,
			Count:            1,
			NavigationTarget: "/admin/automation-rules",
			Fingerprint:      "OP_ALERT:" + id + ":" + createdAt,
			Acknowledgeable:  canAck,
			AlertID:          id,
			UpdatedAt:        createdAt,
		})
	}
	return out
}

func normalizeFeedSeverity(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "critical", "error", "high":
		return "critical"
	case "info", "low":
		return "info"
	default:
		return "warning"
	}
}

func formatOperationalAlertTitle(alertType string) string {
	clean := strings.TrimSpace(alertType)
	if clean == "" {
		return "Automation Stability Alert"
	}
	parts := strings.Split(strings.ToLower(clean), "_")
	for i, p := range parts {
		if len(p) > 0 {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(parts, " ")
}
