package insurance

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/janayuv/import-manager-next/backend/database/transactions"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/pkg/finance/customs/valuation"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/cbic_rates"
	"github.com/janayuv/import-manager-next/backend/services/security"
)

const (
	openCoverConfigKey  = "open_cover_insurance_config"
	defaultReminderDays = 7
)

// Service manages Open Cover marine insurance configuration, per-shipment declarations,
// email dispatch tracking, policy number receipt, and 7-day overdue alerts.
type Service struct {
	db      *sql.DB
	sec     *security.Service
	audit   *audit.Service
	cbic    *cbic_rates.Service
	nowFunc func() time.Time
}

// NewService constructs a new Open Cover insurance service.
func NewService(db *sql.DB, sec *security.Service, aud *audit.Service, cbic *cbic_rates.Service) *Service {
	return &Service{
		db:      db,
		sec:     sec,
		audit:   aud,
		cbic:    cbic,
		nowFunc: time.Now,
	}
}

// SetDB rebinds the service to an active database handle.
func (s *Service) SetDB(db *sql.DB) {
	s.db = db
}

func (s *Service) now() time.Time {
	if s.nowFunc != nil {
		return s.nowFunc()
	}
	return time.Now()
}

func (s *Service) todayDate() string {
	return s.now().Format("2006-01-02")
}

func defaultOpenCoverConfig() models.OpenCoverConfig {
	return models.OpenCoverConfig{
		PolicyReminderDays: defaultReminderDays,
	}
}

func normalizeOpenCoverConfig(cfg models.OpenCoverConfig) models.OpenCoverConfig {
	cfg.OpenCoverPolicyNumber = strings.TrimSpace(cfg.OpenCoverPolicyNumber)
	cfg.AgentName = strings.TrimSpace(cfg.AgentName)
	cfg.AgentEmail = strings.TrimSpace(cfg.AgentEmail)
	cfg.AgentCC = strings.TrimSpace(cfg.AgentCC)
	cfg.DefaultLocationTo = strings.TrimSpace(cfg.DefaultLocationTo)
	cfg.DefaultPortOfDischarge = strings.TrimSpace(cfg.DefaultPortOfDischarge)
	cfg.DefaultPackaging = strings.TrimSpace(cfg.DefaultPackaging)
	if cfg.PolicyReminderDays < 1 {
		cfg.PolicyReminderDays = defaultReminderDays
	}
	return cfg
}

// GetConfig returns the global Open Cover marine insurance policy and agent defaults.
func (s *Service) GetConfig() (models.OpenCoverConfig, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return models.OpenCoverConfig{}, err
	}
	return s.getConfigInternal()
}

func (s *Service) getConfigInternal() (models.OpenCoverConfig, error) {
	if s.db == nil {
		return models.OpenCoverConfig{}, errors.New("insurance service database is not initialized")
	}
	var raw string
	err := s.db.QueryRow(`SELECT value FROM app_settings WHERE key = ?`, openCoverConfigKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return defaultOpenCoverConfig(), nil
	}
	if err != nil {
		return models.OpenCoverConfig{}, fmt.Errorf("load open cover config: %w", err)
	}
	cfg := defaultOpenCoverConfig()
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return defaultOpenCoverConfig(), nil
	}
	return normalizeOpenCoverConfig(cfg), nil
}

// SaveConfig validates and persists global Open Cover insurance configuration into app_settings.
func (s *Service) SaveConfig(in models.OpenCoverConfig) (models.OpenCoverConfig, error) {
	sess, err := s.sec.RequirePermission(security.PermDataWrite)
	if err != nil {
		return models.OpenCoverConfig{}, err
	}
	if s.db == nil {
		return models.OpenCoverConfig{}, errors.New("insurance service database is not initialized")
	}

	prev, _ := s.getConfigInternal()
	cfg := normalizeOpenCoverConfig(in)

	blob, err := json.Marshal(cfg)
	if err != nil {
		return models.OpenCoverConfig{}, fmt.Errorf("marshal open cover config: %w", err)
	}
	now := s.now().UTC().Format(time.RFC3339)

	if _, err := s.db.Exec(`
		INSERT INTO app_settings (key, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		openCoverConfigKey, string(blob), now,
	); err != nil {
		return models.OpenCoverConfig{}, fmt.Errorf("save open cover config: %w", err)
	}

	s.invalidateDashboardCache()
	if s.audit != nil {
		_ = s.audit.RecordTableAudit("app_settings", openCoverConfigKey, "UPDATE", sess.UserID, prev, cfg, nil)
	}
	return cfg, nil
}

type shipmentContext struct {
	ShipmentID      string
	SupplierID      string
	SupplierName    string
	SupplierCountry string
	InvoiceNumber   string
	InvoiceDate     string
	GoodsCategory   string
	InvoiceValueFC  float64
	InvoiceCurrency string
	Incoterm        string
	IsBuyerScope    bool
	ShipmentMode    string
	BLAWBNumber     string
	BLAWBDate       string
	IsFrozen        bool
	CompanyCity     string
}

type intimationRow struct {
	ID                    string
	ShipmentID            string
	Incoterm              string
	IsBuyerScope          bool
	Decision              string
	DecisionReason        string
	DecidedBy             string
	DecidedAt             string
	DescriptionOfGoods    string
	Packaging             string
	InvoiceCurrency       string
	InvoiceValueFC        float64
	CBICRateDate          string
	CBICExchangeRate      float64
	CBICNotificationNo    string
	InvoiceValueINR       float64
	InvoiceValuePlus10INR float64
	FinalSumInsuredINR    float64
	TransitMode           string
	LocationFrom          string
	LocationTo            string
	PortOfLoading         string
	PortOfDischarge       string
	BLAWBLRGRNo           string
	BLAWBLRGRDate         string
	EmailSentAt           string
	EmailSentTo           string
	EmailSubject          string
	PolicyNumber          string
	PolicyDate            string
	PolicyEnteredAt       string
	PolicyEnteredBy       string
	Remarks               string
	CreatedAt             string
	UpdatedAt             string
}

func (s *Service) loadShipmentContext(shipmentID string) (shipmentContext, error) {
	id := strings.TrimSpace(shipmentID)
	if id == "" {
		return shipmentContext{}, errors.New("shipmentId is required")
	}

	var ctx shipmentContext
	var frozenInt int
	err := s.db.QueryRow(`
		SELECT s.id, s.supplier_id, COALESCE(sup.supplier_name, ''), COALESCE(sup.country, ''),
		       s.invoice_number, s.invoice_date, s.goods_category, s.invoice_value,
		       s.invoice_currency, s.incoterm, COALESCE(s.shipment_mode, ''),
		       COALESCE(s.bl_awb_number, ''), COALESCE(s.bl_awb_date, ''), COALESCE(s.is_frozen, 0)
		FROM shipments s
		LEFT JOIN suppliers sup ON sup.id = s.supplier_id AND sup.deleted_at IS NULL
		WHERE s.id = ? AND s.deleted_at IS NULL`, id,
	).Scan(
		&ctx.ShipmentID, &ctx.SupplierID, &ctx.SupplierName, &ctx.SupplierCountry,
		&ctx.InvoiceNumber, &ctx.InvoiceDate, &ctx.GoodsCategory, &ctx.InvoiceValueFC,
		&ctx.InvoiceCurrency, &ctx.Incoterm, &ctx.ShipmentMode,
		&ctx.BLAWBNumber, &ctx.BLAWBDate, &frozenInt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return shipmentContext{}, fmt.Errorf("shipment %q not found", id)
	}
	if err != nil {
		return shipmentContext{}, fmt.Errorf("load shipment context: %w", err)
	}

	rule := valuation.GetIncotermRule(ctx.Incoterm)
	ctx.Incoterm = rule.Code
	ctx.IsBuyerScope = !rule.InsuranceIncluded
	ctx.IsFrozen = frozenInt != 0

	_ = s.db.QueryRow(`SELECT COALESCE(city, '') FROM company_profile ORDER BY created_at DESC LIMIT 1`).Scan(&ctx.CompanyCity)
	ctx.CompanyCity = strings.TrimSpace(ctx.CompanyCity)

	return ctx, nil
}

func (s *Service) loadIntimationRow(shipmentID string) (*intimationRow, error) {
	var r intimationRow
	var isBuyer int
	err := s.db.QueryRow(`
		SELECT id, shipment_id, incoterm, is_buyer_scope, decision, decision_reason,
		       decided_by, decided_at, description_of_goods, packaging,
		       invoice_currency, invoice_value_fc, cbic_rate_date, cbic_exchange_rate,
		       cbic_notification_no, invoice_value_inr, invoice_value_plus_10_inr,
		       final_sum_insured_inr, transit_mode, location_from, location_to,
		       port_of_loading, port_of_discharge, bl_awb_lr_gr_no, bl_awb_lr_gr_date,
		       email_sent_at, email_sent_to, email_subject, policy_number,
		       policy_date, policy_entered_at, policy_entered_by, remarks,
		       created_at, updated_at
		FROM shipment_insurance_intimations
		WHERE shipment_id = ?`, shipmentID,
	).Scan(
		&r.ID, &r.ShipmentID, &r.Incoterm, &isBuyer, &r.Decision, &r.DecisionReason,
		&r.DecidedBy, &r.DecidedAt, &r.DescriptionOfGoods, &r.Packaging,
		&r.InvoiceCurrency, &r.InvoiceValueFC, &r.CBICRateDate, &r.CBICExchangeRate,
		&r.CBICNotificationNo, &r.InvoiceValueINR, &r.InvoiceValuePlus10INR,
		&r.FinalSumInsuredINR, &r.TransitMode, &r.LocationFrom, &r.LocationTo,
		&r.PortOfLoading, &r.PortOfDischarge, &r.BLAWBLRGRNo, &r.BLAWBLRGRDate,
		&r.EmailSentAt, &r.EmailSentTo, &r.EmailSubject, &r.PolicyNumber,
		&r.PolicyDate, &r.PolicyEnteredAt, &r.PolicyEnteredBy, &r.Remarks,
		&r.CreatedAt, &r.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load insurance intimation: %w", err)
	}
	r.IsBuyerScope = isBuyer != 0
	return &r, nil
}

func (s *Service) resolveTodayCBICRate(currency, today string) (rate float64, rateDate string, notifNo string, missing bool) {
	curr := strings.ToUpper(strings.TrimSpace(currency))
	if curr == "INR" {
		return 1.0, today, "INR Base", false
	}
	if curr == "" || s.cbic == nil {
		return 0, today, "", true
	}
	eff, err := s.cbic.GetEffectiveRate(curr, today)
	if err != nil || eff.ExchangeRate <= 0 {
		return 0, today, "", true
	}
	return eff.ExchangeRate, today, eff.NotificationNumber, false
}

func buildPrefilledDefaults(ctx shipmentContext, cfg models.OpenCoverConfig) (desc, packaging, locFrom, locTo, pod, mode, blNo, blDate string) {
	locTo = strings.TrimSpace(cfg.DefaultLocationTo)
	if locTo == "" {
		locTo = ctx.CompanyCity
	}
	return strings.TrimSpace(ctx.GoodsCategory),
		strings.TrimSpace(cfg.DefaultPackaging),
		strings.TrimSpace(ctx.SupplierCountry),
		locTo,
		strings.TrimSpace(cfg.DefaultPortOfDischarge),
		strings.TrimSpace(ctx.ShipmentMode),
		strings.TrimSpace(ctx.BLAWBNumber),
		strings.TrimSpace(ctx.BLAWBDate)
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func deriveInsuranceStatus(decision, emailSentAt, policyNumber, refDate string, reminderDays int) (status string, daysSince int, isOverdue bool) {
	if reminderDays < 1 {
		reminderDays = defaultReminderDays
	}
	dec := strings.ToUpper(strings.TrimSpace(decision))
	sent := strings.TrimSpace(emailSentAt)
	pol := strings.TrimSpace(policyNumber)

	if len(sent) >= 10 && len(refDate) >= 10 {
		sentParsed, errSent := time.Parse("2006-01-02", sent[:10])
		refParsed, errRef := time.Parse("2006-01-02", refDate[:10])
		if errSent == nil && errRef == nil {
			daysSince = int(refParsed.Sub(sentParsed).Hours() / 24)
			if daysSince < 0 {
				daysSince = 0
			}
		}
	}

	if dec == models.InsuranceDecisionNotRequired {
		return models.InsuranceStatusNotRequired, daysSince, false
	}
	if pol != "" {
		return models.InsuranceStatusPolicyReceived, daysSince, false
	}
	if dec == "" || dec == models.InsuranceDecisionPending {
		return models.InsuranceStatusPendingDecision, 0, false
	}
	if sent != "" {
		if daysSince >= reminderDays {
			return models.InsuranceStatusOverduePolicy, daysSince, true
		}
		return models.InsuranceStatusEmailSentAwaitingPolicy, daysSince, false
	}
	return models.InsuranceStatusApplyDraft, 0, false
}

// GetForShipment loads a shipment's insurance intimation state, prefill defaults, today's CBIC rate, and derived workflow status.
func (s *Service) GetForShipment(shipmentID string) (models.ShipmentInsuranceDetail, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return models.ShipmentInsuranceDetail{}, err
	}
	if s.db == nil {
		return models.ShipmentInsuranceDetail{}, errors.New("insurance service database is not initialized")
	}
	return s.getForShipmentInternal(shipmentID)
}

func (s *Service) getForShipmentInternal(shipmentID string) (models.ShipmentInsuranceDetail, error) {
	ctx, err := s.loadShipmentContext(shipmentID)
	if err != nil {
		return models.ShipmentInsuranceDetail{}, err
	}
	cfg, err := s.getConfigInternal()
	if err != nil {
		return models.ShipmentInsuranceDetail{}, err
	}
	row, err := s.loadIntimationRow(ctx.ShipmentID)
	if err != nil {
		return models.ShipmentInsuranceDetail{}, err
	}

	today := s.todayDate()
	liveRate, liveDate, liveNotif, rateMissing := s.resolveTodayCBICRate(ctx.InvoiceCurrency, today)

	detail := models.ShipmentInsuranceDetail{
		ShipmentID:             ctx.ShipmentID,
		SupplierName:           ctx.SupplierName,
		InvoiceNumber:          ctx.InvoiceNumber,
		InvoiceDate:            ctx.InvoiceDate,
		Incoterm:               ctx.Incoterm,
		IsBuyerScope:           ctx.IsBuyerScope,
		Decision:               models.InsuranceDecisionPending,
		InvoiceCurrency:        strings.ToUpper(strings.TrimSpace(ctx.InvoiceCurrency)),
		InvoiceValueFC:         ctx.InvoiceValueFC,
		LiveCBICRate:           liveRate,
		LiveCBICDate:           liveDate,
		LiveCBICNotificationNo: liveNotif,
		CBICRateMissing:        rateMissing,
		ReminderDays:           cfg.PolicyReminderDays,
		IsFrozen:               ctx.IsFrozen,
	}

	if row != nil {
		detail.ID = row.ID
		detail.Decision = row.Decision
		detail.DecisionReason = row.DecisionReason
		detail.DecidedBy = row.DecidedBy
		detail.DecidedAt = row.DecidedAt
		detail.DescriptionOfGoods = row.DescriptionOfGoods
		detail.Packaging = row.Packaging
		detail.CBICRateDate = row.CBICRateDate
		detail.CBICExchangeRate = row.CBICExchangeRate
		detail.CBICNotificationNo = row.CBICNotificationNo
		detail.FinalSumInsuredINR = row.FinalSumInsuredINR
		detail.TransitMode = row.TransitMode
		detail.LocationFrom = row.LocationFrom
		detail.LocationTo = row.LocationTo
		detail.PortOfLoading = row.PortOfLoading
		detail.PortOfDischarge = row.PortOfDischarge
		detail.BLAWBLRGRNo = row.BLAWBLRGRNo
		detail.BLAWBLRGRDate = row.BLAWBLRGRDate
		detail.EmailSentAt = row.EmailSentAt
		detail.EmailSentTo = row.EmailSentTo
		detail.EmailSubject = row.EmailSubject
		detail.PolicyNumber = row.PolicyNumber
		detail.PolicyDate = row.PolicyDate
		detail.PolicyEnteredAt = row.PolicyEnteredAt
		detail.PolicyEnteredBy = row.PolicyEnteredBy
		detail.Remarks = row.Remarks
		detail.CreatedAt = row.CreatedAt
		detail.UpdatedAt = row.UpdatedAt
	} else {
		detail.DescriptionOfGoods, detail.Packaging, detail.LocationFrom, detail.LocationTo,
			detail.PortOfDischarge, detail.TransitMode, detail.BLAWBLRGRNo, detail.BLAWBLRGRDate =
			buildPrefilledDefaults(ctx, cfg)
		if !rateMissing {
			detail.CBICExchangeRate = liveRate
			detail.CBICRateDate = liveDate
			detail.CBICNotificationNo = liveNotif
		}
	}

	detail.InvoiceValueINR = round2(detail.InvoiceValueFC * detail.CBICExchangeRate)
	detail.InvoiceValuePlus10INR = round2(detail.InvoiceValueINR * 1.10)
	if detail.FinalSumInsuredINR <= 0 {
		detail.FinalSumInsuredINR = detail.InvoiceValuePlus10INR
	}

	detail.DerivedStatus, detail.DaysSinceEmailSent, detail.IsOverdue = deriveInsuranceStatus(
		detail.Decision, detail.EmailSentAt, detail.PolicyNumber, today, cfg.PolicyReminderDays,
	)

	return detail, nil
}

// ListStatusesForShipments returns lightweight insurance status summaries for a batch of shipment IDs.
func (s *Service) ListStatusesForShipments(shipmentIDs []string) (map[string]models.ShipmentInsuranceStatusSummary, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return nil, err
	}
	if s.db == nil {
		return nil, errors.New("insurance service database is not initialized")
	}

	out := make(map[string]models.ShipmentInsuranceStatusSummary)
	uniqueIDs := make([]string, 0, len(shipmentIDs))
	seen := make(map[string]struct{}, len(shipmentIDs))
	for _, raw := range shipmentIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		uniqueIDs = append(uniqueIDs, id)
	}
	if len(uniqueIDs) == 0 {
		return out, nil
	}

	cfg, err := s.getConfigInternal()
	if err != nil {
		return nil, err
	}
	today := s.todayDate()

	placeholders := strings.Repeat("?,", len(uniqueIDs))
	placeholders = placeholders[:len(placeholders)-1]
	args := make([]any, len(uniqueIDs))
	for i, id := range uniqueIDs {
		args[i] = id
	}

	query := fmt.Sprintf(`
		SELECT s.id, s.incoterm,
		       COALESCE(sii.decision, 'PENDING'),
		       COALESCE(sii.email_sent_at, ''),
		       COALESCE(sii.policy_number, '')
		FROM shipments s
		LEFT JOIN shipment_insurance_intimations sii ON sii.shipment_id = s.id
		WHERE s.deleted_at IS NULL AND s.id IN (%s)`, placeholders)

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("list insurance statuses: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var id, incoterm, decision, emailSentAt, policyNo string
		if err := rows.Scan(&id, &incoterm, &decision, &emailSentAt, &policyNo); err != nil {
			return nil, fmt.Errorf("scan insurance status: %w", err)
		}
		rule := valuation.GetIncotermRule(incoterm)
		status, daysSince, isOverdue := deriveInsuranceStatus(decision, emailSentAt, policyNo, today, cfg.PolicyReminderDays)
		out[id] = models.ShipmentInsuranceStatusSummary{
			ShipmentID:         id,
			Incoterm:           rule.Code,
			IsBuyerScope:       !rule.InsuranceIncluded,
			Decision:           decision,
			EmailSentAt:        emailSentAt,
			PolicyNumber:       policyNo,
			DerivedStatus:      status,
			DaysSinceEmailSent: daysSince,
			IsOverdue:          isOverdue,
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate insurance statuses: %w", err)
	}
	return out, nil
}

func (s *Service) upsertDeclarationTx(
	tx *sql.Tx,
	ctx shipmentContext,
	prev *intimationRow,
	in models.SaveShipmentInsuranceInput,
	userID string,
) (string, string, error) {
	dec := strings.ToUpper(strings.TrimSpace(in.Decision))
	switch dec {
	case models.InsuranceDecisionPending, models.InsuranceDecisionApply, models.InsuranceDecisionNotRequired:
	default:
		return "", "", fmt.Errorf("invalid insurance decision %q", in.Decision)
	}

	if dec == models.InsuranceDecisionApply {
		if in.CBICExchangeRate <= 0 {
			return "", "", errors.New("cbicExchangeRate must be greater than 0 when decision is APPLY")
		}
		if in.FinalSumInsuredINR <= 0 {
			return "", "", errors.New("finalSumInsuredInr must be greater than 0 when decision is APPLY")
		}
	}

	rowID := uuid.NewString()
	action := "CREATE"
	if prev != nil {
		rowID = prev.ID
		action = "UPDATE"
	}

	nowUTC := s.now().UTC().Format(time.RFC3339)
	nowLocal := s.now().Format("2006-01-02 15:04:05")
	invoiceINR := round2(ctx.InvoiceValueFC * in.CBICExchangeRate)
	invoicePlus10 := round2(invoiceINR * 1.10)
	isBuyerInt := 0
	if ctx.IsBuyerScope {
		isBuyerInt = 1
	}

	_, err := tx.Exec(`
		INSERT INTO shipment_insurance_intimations (
			id, shipment_id, incoterm, is_buyer_scope, decision, decision_reason,
			decided_by, decided_at, description_of_goods, packaging,
			invoice_currency, invoice_value_fc, cbic_rate_date, cbic_exchange_rate,
			cbic_notification_no, invoice_value_inr, invoice_value_plus_10_inr,
			final_sum_insured_inr, transit_mode, location_from, location_to,
			port_of_loading, port_of_discharge, bl_awb_lr_gr_no, bl_awb_lr_gr_date,
			remarks, created_at, updated_at
		) VALUES (
			?, ?, ?, ?, ?, ?, ?, ?, ?, ?,
			?, ?, ?, ?, ?, ?, ?, ?, ?, ?,
			?, ?, ?, ?, ?, ?, ?, ?
		)
		ON CONFLICT(shipment_id) DO UPDATE SET
			incoterm = excluded.incoterm,
			is_buyer_scope = excluded.is_buyer_scope,
			decision = excluded.decision,
			decision_reason = excluded.decision_reason,
			decided_by = excluded.decided_by,
			decided_at = excluded.decided_at,
			description_of_goods = excluded.description_of_goods,
			packaging = excluded.packaging,
			invoice_currency = excluded.invoice_currency,
			invoice_value_fc = excluded.invoice_value_fc,
			cbic_rate_date = excluded.cbic_rate_date,
			cbic_exchange_rate = excluded.cbic_exchange_rate,
			cbic_notification_no = excluded.cbic_notification_no,
			invoice_value_inr = excluded.invoice_value_inr,
			invoice_value_plus_10_inr = excluded.invoice_value_plus_10_inr,
			final_sum_insured_inr = excluded.final_sum_insured_inr,
			transit_mode = excluded.transit_mode,
			location_from = excluded.location_from,
			location_to = excluded.location_to,
			port_of_loading = excluded.port_of_loading,
			port_of_discharge = excluded.port_of_discharge,
			bl_awb_lr_gr_no = excluded.bl_awb_lr_gr_no,
			bl_awb_lr_gr_date = excluded.bl_awb_lr_gr_date,
			remarks = excluded.remarks,
			updated_at = excluded.updated_at`,
		rowID, ctx.ShipmentID, ctx.Incoterm, isBuyerInt, dec, strings.TrimSpace(in.DecisionReason),
		userID, nowUTC, strings.TrimSpace(in.DescriptionOfGoods), strings.TrimSpace(in.Packaging),
		strings.ToUpper(strings.TrimSpace(ctx.InvoiceCurrency)), ctx.InvoiceValueFC,
		strings.TrimSpace(in.CBICRateDate), in.CBICExchangeRate, strings.TrimSpace(in.CBICNotificationNo),
		invoiceINR, invoicePlus10, in.FinalSumInsuredINR,
		strings.TrimSpace(in.TransitMode), strings.TrimSpace(in.LocationFrom), strings.TrimSpace(in.LocationTo),
		strings.TrimSpace(in.PortOfLoading), strings.TrimSpace(in.PortOfDischarge),
		strings.TrimSpace(in.BLAWBLRGRNo), strings.TrimSpace(in.BLAWBLRGRDate),
		strings.TrimSpace(in.Remarks), nowLocal, nowLocal,
	)
	if err != nil {
		return "", "", fmt.Errorf("save insurance intimation: %w", err)
	}
	return rowID, action, nil
}

// SaveIntimation upserts the manual insurance decision and 15-column declaration fields for a shipment.
func (s *Service) SaveIntimation(in models.SaveShipmentInsuranceInput) (models.ShipmentInsuranceDetail, error) {
	sess, err := s.sec.RequirePermission(security.PermDataWrite)
	if err != nil {
		return models.ShipmentInsuranceDetail{}, err
	}
	if s.db == nil {
		return models.ShipmentInsuranceDetail{}, errors.New("insurance service database is not initialized")
	}

	ctx, err := s.loadShipmentContext(in.ShipmentID)
	if err != nil {
		return models.ShipmentInsuranceDetail{}, err
	}

	prev, err := s.loadIntimationRow(ctx.ShipmentID)
	if err != nil {
		return models.ShipmentInsuranceDetail{}, err
	}

	var rowID, action string
	if err := transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
		var txErr error
		rowID, action, txErr = s.upsertDeclarationTx(tx, ctx, prev, in, sess.UserID)
		return txErr
	}); err != nil {
		return models.ShipmentInsuranceDetail{}, err
	}

	s.invalidateDashboardCache()
	after, _ := s.loadIntimationRow(ctx.ShipmentID)
	if s.audit != nil {
		_ = s.audit.RecordTableAudit("shipment_insurance_intimations", rowID, action, sess.UserID, prev, after, nil)
	}
	return s.getForShipmentInternal(ctx.ShipmentID)
}

type prefillData struct {
	Config      models.OpenCoverConfig
	LiveRate    float64
	LiveDate    string
	LiveNotif   string
	RateMissing bool
}

func (s *Service) preparePrefillData(ctx shipmentContext) (prefillData, error) {
	cfg, err := s.getConfigInternal()
	if err != nil {
		return prefillData{}, err
	}
	liveRate, liveDate, liveNotif, missing := s.resolveTodayCBICRate(ctx.InvoiceCurrency, s.todayDate())
	return prefillData{
		Config:      cfg,
		LiveRate:    liveRate,
		LiveDate:    liveDate,
		LiveNotif:   liveNotif,
		RateMissing: missing,
	}, nil
}

type prefillInsertParams struct {
	Decision        string
	UserID          string
	PolicyNumber    string
	PolicyDate      string
	PolicyEnteredAt string
	PolicyEnteredBy string
	Remarks         string
}

func (s *Service) insertPrefilledIntimationTx(tx *sql.Tx, ctx shipmentContext, prefill prefillData, p prefillInsertParams) (string, error) {
	desc, pkg, locFrom, locTo, pod, mode, blNo, blDate := buildPrefilledDefaults(ctx, prefill.Config)
	invoiceINR := round2(ctx.InvoiceValueFC * prefill.LiveRate)
	plus10 := round2(invoiceINR * 1.10)
	isBuyerInt := 0
	if ctx.IsBuyerScope {
		isBuyerInt = 1
	}

	rowID := uuid.NewString()
	nowUTC := s.now().UTC().Format(time.RFC3339)
	nowLocal := s.now().Format("2006-01-02 15:04:05")

	if _, err := tx.Exec(`
		INSERT INTO shipment_insurance_intimations (
			id, shipment_id, incoterm, is_buyer_scope, decision, decided_by, decided_at,
			description_of_goods, packaging, invoice_currency, invoice_value_fc,
			cbic_rate_date, cbic_exchange_rate, cbic_notification_no,
			invoice_value_inr, invoice_value_plus_10_inr, final_sum_insured_inr,
			transit_mode, location_from, location_to, port_of_discharge,
			bl_awb_lr_gr_no, bl_awb_lr_gr_date,
			policy_number, policy_date, policy_entered_at, policy_entered_by,
			remarks, created_at, updated_at
		) VALUES (
			?, ?, ?, ?, ?, ?, ?, ?, ?, ?,
			?, ?, ?, ?, ?, ?, ?, ?, ?, ?,
			?, ?, ?, ?, ?, ?, ?, ?, ?, ?
		)`,
		rowID, ctx.ShipmentID, ctx.Incoterm, isBuyerInt, p.Decision, p.UserID, nowUTC,
		desc, pkg, strings.ToUpper(strings.TrimSpace(ctx.InvoiceCurrency)), ctx.InvoiceValueFC,
		prefill.LiveDate, prefill.LiveRate, prefill.LiveNotif, invoiceINR, plus10, plus10,
		mode, locFrom, locTo, pod, blNo, blDate,
		p.PolicyNumber, p.PolicyDate, p.PolicyEnteredAt, p.PolicyEnteredBy,
		p.Remarks, nowLocal, nowLocal,
	); err != nil {
		return "", err
	}
	return rowID, nil
}

// MarkEmailSent records intimation email dispatch and optionally persists declaration edits, setting decision = APPLY.
func (s *Service) MarkEmailSent(in models.MarkInsuranceEmailSentInput) (models.ShipmentInsuranceDetail, error) {
	sess, err := s.sec.RequirePermission(security.PermDataWrite)
	if err != nil {
		return models.ShipmentInsuranceDetail{}, err
	}
	if s.db == nil {
		return models.ShipmentInsuranceDetail{}, errors.New("insurance service database is not initialized")
	}

	ctx, err := s.loadShipmentContext(in.ShipmentID)
	if err != nil {
		return models.ShipmentInsuranceDetail{}, err
	}

	sentAt := strings.TrimSpace(in.EmailSentAt)
	if sentAt == "" {
		sentAt = s.todayDate()
	}
	if len(sentAt) < 10 {
		return models.ShipmentInsuranceDetail{}, fmt.Errorf("invalid emailSentAt %q: expected YYYY-MM-DD or RFC3339", sentAt)
	}
	if _, err := time.Parse("2006-01-02", sentAt[:10]); err != nil {
		return models.ShipmentInsuranceDetail{}, fmt.Errorf("invalid emailSentAt date %q: %w", sentAt, err)
	}

	prev, err := s.loadIntimationRow(ctx.ShipmentID)
	if err != nil {
		return models.ShipmentInsuranceDetail{}, err
	}

	var prefill prefillData
	if in.Declaration == nil {
		if prev == nil {
			prefill, err = s.preparePrefillData(ctx)
			if err != nil {
				return models.ShipmentInsuranceDetail{}, err
			}
			if prefill.RateMissing || prefill.LiveRate <= 0 {
				return models.ShipmentInsuranceDetail{}, errors.New("cbicExchangeRate must be greater than 0 when decision is APPLY (today's CBIC rate is missing; pass declaration with rate)")
			}
			plus10 := round2(round2(ctx.InvoiceValueFC*prefill.LiveRate) * 1.10)
			if plus10 <= 0 {
				return models.ShipmentInsuranceDetail{}, errors.New("finalSumInsuredInr must be greater than 0 when decision is APPLY")
			}
		} else {
			if prev.CBICExchangeRate <= 0 {
				return models.ShipmentInsuranceDetail{}, errors.New("cbicExchangeRate must be greater than 0 when decision is APPLY")
			}
			if prev.FinalSumInsuredINR <= 0 {
				return models.ShipmentInsuranceDetail{}, errors.New("finalSumInsuredInr must be greater than 0 when decision is APPLY")
			}
		}
	}

	var rowID, action string
	nowUTC := s.now().UTC().Format(time.RFC3339)
	nowLocal := s.now().Format("2006-01-02 15:04:05")

	if err := transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
		if in.Declaration != nil {
			decl := *in.Declaration
			decl.ShipmentID = ctx.ShipmentID
			decl.Decision = models.InsuranceDecisionApply
			var txErr error
			rowID, action, txErr = s.upsertDeclarationTx(tx, ctx, prev, decl, sess.UserID)
			if txErr != nil {
				return txErr
			}
		} else if prev == nil {
			var txErr error
			rowID, txErr = s.insertPrefilledIntimationTx(tx, ctx, prefill, prefillInsertParams{
				Decision: models.InsuranceDecisionApply,
				UserID:   sess.UserID,
			})
			if txErr != nil {
				return fmt.Errorf("create intimation for email dispatch: %w", txErr)
			}
			action = "CREATE"
		} else {
			rowID = prev.ID
			action = "UPDATE"
		}

		if _, err := tx.Exec(`
			UPDATE shipment_insurance_intimations
			SET decision = ?,
			    decided_by = CASE WHEN TRIM(decided_by) = '' THEN ? ELSE decided_by END,
			    decided_at = CASE WHEN TRIM(decided_at) = '' THEN ? ELSE decided_at END,
			    email_sent_at = ?,
			    email_sent_to = ?,
			    email_subject = ?,
			    updated_at = ?
			WHERE shipment_id = ?`,
			models.InsuranceDecisionApply, sess.UserID, nowUTC,
			sentAt, strings.TrimSpace(in.EmailSentTo), strings.TrimSpace(in.EmailSubject),
			nowLocal, ctx.ShipmentID,
		); err != nil {
			return fmt.Errorf("mark insurance email sent: %w", err)
		}
		return nil
	}); err != nil {
		return models.ShipmentInsuranceDetail{}, err
	}

	s.invalidateDashboardCache()
	after, _ := s.loadIntimationRow(ctx.ShipmentID)
	if s.audit != nil && after != nil {
		_ = s.audit.RecordTableAudit("shipment_insurance_intimations", rowID, action, sess.UserID, prev, after, nil)
	}
	return s.getForShipmentInternal(ctx.ShipmentID)
}

// RecordPolicyNumber records or corrects the returned insurance policy number, even when the shipment is frozen.
func (s *Service) RecordPolicyNumber(in models.RecordInsurancePolicyInput) (models.ShipmentInsuranceDetail, error) {
	sess, err := s.sec.RequirePermission(security.PermDataWrite)
	if err != nil {
		return models.ShipmentInsuranceDetail{}, err
	}
	if s.db == nil {
		return models.ShipmentInsuranceDetail{}, errors.New("insurance service database is not initialized")
	}

	ctx, err := s.loadShipmentContext(in.ShipmentID)
	if err != nil {
		return models.ShipmentInsuranceDetail{}, err
	}

	policyNo := strings.TrimSpace(in.PolicyNumber)
	if policyNo == "" && !in.AllowClear {
		return models.ShipmentInsuranceDetail{}, errors.New("policyNumber is required")
	}

	prev, err := s.loadIntimationRow(ctx.ShipmentID)
	if err != nil {
		return models.ShipmentInsuranceDetail{}, err
	}

	var prefill prefillData
	if prev == nil {
		prefill, err = s.preparePrefillData(ctx)
		if err != nil {
			return models.ShipmentInsuranceDetail{}, err
		}
	}

	nowUTC := s.now().UTC().Format(time.RFC3339)
	nowLocal := s.now().Format("2006-01-02 15:04:05")
	policyDate := strings.TrimSpace(in.PolicyDate)
	remarks := strings.TrimSpace(in.Remarks)

	enteredAt := ""
	enteredBy := ""
	if policyNo != "" {
		enteredAt = nowUTC
		enteredBy = sess.UserID
	} else {
		policyDate = ""
	}

	var rowID string
	action := "UPDATE"
	if err := transactions.WithinTx(context.Background(), s.db, func(tx *sql.Tx) error {
		if prev == nil {
			action = "CREATE"
			dec := models.InsuranceDecisionApply
			if policyNo == "" {
				dec = models.InsuranceDecisionPending
			}
			var txErr error
			rowID, txErr = s.insertPrefilledIntimationTx(tx, ctx, prefill, prefillInsertParams{
				Decision:        dec,
				UserID:          sess.UserID,
				PolicyNumber:    policyNo,
				PolicyDate:      policyDate,
				PolicyEnteredAt: enteredAt,
				PolicyEnteredBy: enteredBy,
				Remarks:         remarks,
			})
			if txErr != nil {
				return fmt.Errorf("insert policy receipt: %w", txErr)
			}
			return nil
		}

		rowID = prev.ID
		dec := strings.ToUpper(strings.TrimSpace(prev.Decision))
		if policyNo != "" && (dec == "" || dec == models.InsuranceDecisionPending || dec == models.InsuranceDecisionNotRequired) {
			dec = models.InsuranceDecisionApply
		}
		nextRemarks := prev.Remarks
		if remarks != "" {
			nextRemarks = remarks
		}
		if _, err := tx.Exec(`
			UPDATE shipment_insurance_intimations
			SET decision = ?,
			    policy_number = ?,
			    policy_date = ?,
			    policy_entered_at = ?,
			    policy_entered_by = ?,
			    remarks = ?,
			    updated_at = ?
			WHERE shipment_id = ?`,
			dec, policyNo, policyDate, enteredAt, enteredBy, nextRemarks, nowLocal, ctx.ShipmentID,
		); err != nil {
			return fmt.Errorf("update policy receipt: %w", err)
		}
		return nil
	}); err != nil {
		return models.ShipmentInsuranceDetail{}, err
	}

	s.invalidateDashboardCache()
	after, _ := s.loadIntimationRow(ctx.ShipmentID)
	if s.audit != nil {
		_ = s.audit.RecordTableAudit("shipment_insurance_intimations", rowID, action, sess.UserID, prev, after, nil)
	}
	return s.getForShipmentInternal(ctx.ShipmentID)
}

func (s *Service) normalizeReferenceDate(referenceDate string) (string, error) {
	ref := strings.TrimSpace(referenceDate)
	if ref == "" {
		return s.todayDate(), nil
	}
	if len(ref) < 10 {
		return "", fmt.Errorf("invalid referenceDate %q: expected YYYY-MM-DD", referenceDate)
	}
	ref = ref[:10]
	if _, err := time.Parse("2006-01-02", ref); err != nil {
		return "", fmt.Errorf("invalid referenceDate %q: %w", referenceDate, err)
	}
	return ref, nil
}

// ListOverdue returns active shipments with decision=APPLY, email dispatched >= reminderDays ago, and no policy number yet.
func (s *Service) ListOverdue(referenceDate string) ([]models.OverdueInsuranceAlert, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return nil, err
	}
	if s.db == nil {
		return nil, errors.New("insurance service database is not initialized")
	}

	refDate, err := s.normalizeReferenceDate(referenceDate)
	if err != nil {
		return nil, err
	}
	cfg, err := s.getConfigInternal()
	if err != nil {
		return nil, err
	}

	rows, err := s.db.Query(`
		SELECT s.id, s.supplier_id, COALESCE(sup.supplier_name, ''),
		       s.invoice_number, s.invoice_date, s.incoterm,
		       sii.email_sent_at, sii.email_sent_to,
		       CAST(julianday(?) - julianday(substr(sii.email_sent_at, 1, 10)) AS INTEGER) AS days_elapsed,
		       sii.final_sum_insured_inr
		FROM shipment_insurance_intimations sii
		JOIN shipments s ON s.id = sii.shipment_id AND s.deleted_at IS NULL
		LEFT JOIN suppliers sup ON sup.id = s.supplier_id AND sup.deleted_at IS NULL
		WHERE sii.decision = 'APPLY'
		  AND TRIM(sii.email_sent_at) != ''
		  AND TRIM(sii.policy_number) = ''
		  AND CAST(julianday(?) - julianday(substr(sii.email_sent_at, 1, 10)) AS INTEGER) >= ?
		ORDER BY days_elapsed DESC, s.invoice_date ASC`,
		refDate, refDate, cfg.PolicyReminderDays,
	)
	if err != nil {
		return nil, fmt.Errorf("list overdue insurance alerts: %w", err)
	}
	defer rows.Close()

	alerts := []models.OverdueInsuranceAlert{}
	for rows.Next() {
		var a models.OverdueInsuranceAlert
		if err := rows.Scan(
			&a.ShipmentID, &a.SupplierID, &a.SupplierName,
			&a.InvoiceNumber, &a.InvoiceDate, &a.Incoterm,
			&a.EmailSentAt, &a.EmailSentTo, &a.DaysElapsed, &a.FinalSumInsuredINR,
		); err != nil {
			return nil, fmt.Errorf("scan overdue insurance alert: %w", err)
		}
		a.ReminderDays = cfg.PolicyReminderDays
		alerts = append(alerts, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate overdue insurance alerts: %w", err)
	}
	return alerts, nil
}

// GetOverdueCount returns the count of active shipments whose Open Cover policy number is overdue past reminderDays.
func (s *Service) GetOverdueCount(referenceDate string) (int, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return 0, err
	}
	if s.db == nil {
		return 0, errors.New("insurance service database is not initialized")
	}

	refDate, err := s.normalizeReferenceDate(referenceDate)
	if err != nil {
		return 0, err
	}
	cfg, err := s.getConfigInternal()
	if err != nil {
		return 0, err
	}

	var count int
	err = s.db.QueryRow(`
		SELECT COUNT(*)
		FROM shipment_insurance_intimations sii
		JOIN shipments s ON s.id = sii.shipment_id AND s.deleted_at IS NULL
		WHERE sii.decision = 'APPLY'
		  AND TRIM(sii.email_sent_at) != ''
		  AND TRIM(sii.policy_number) = ''
		  AND CAST(julianday(?) - julianday(substr(sii.email_sent_at, 1, 10)) AS INTEGER) >= ?`,
		refDate, cfg.PolicyReminderDays,
	).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count overdue insurance alerts: %w", err)
	}
	return count, nil
}

func (s *Service) invalidateDashboardCache() {
	if s.db != nil {
		_, _ = s.db.Exec(`DELETE FROM dashboard_metrics_cache`)
	}
}
