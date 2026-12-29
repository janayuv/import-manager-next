package repositories

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/janayuv/import-manager-next/backend/database/transactions"
	"github.com/janayuv/import-manager-next/backend/models"
)

// PaymentPORepository handles persistence and financial reconciliation for Purchase Orders,
// staged payment milestones, payment vouchers, allocations, and material receipts.
type PaymentPORepository struct {
	db *sql.DB
}

// NewPaymentPORepository constructs a PaymentPORepository bound to db.
func NewPaymentPORepository(db *sql.DB) *PaymentPORepository {
	return &PaymentPORepository{db: db}
}

// CreatePurchaseOrder saves a new PO, line items, and generates payment milestones in a transaction.
func (r *PaymentPORepository) CreatePurchaseOrder(input models.PurchaseOrderInput) (models.PurchaseOrder, error) {
	if strings.TrimSpace(input.PONumber) == "" {
		return models.PurchaseOrder{}, errors.New("PO number is required")
	}
	if strings.TrimSpace(input.SupplierID) == "" {
		return models.PurchaseOrder{}, errors.New("supplier is required")
	}
	if len(input.LineItems) == 0 {
		return models.PurchaseOrder{}, errors.New("at least one line item is required")
	}

	poID := uuid.New().String()
	if input.Currency == "" {
		input.Currency = "USD"
	}
	if input.ExchangeRate <= 0 {
		input.ExchangeRate = 1.0
	}
	if input.Incoterm == "" {
		input.Incoterm = "FOB"
	}
	if input.PaymentTermsPreset == "" {
		input.PaymentTermsPreset = "100_ADVANCE"
	}
	if input.Status == "" {
		input.Status = "CONFIRMED"
	}

	var totalAmount float64
	for _, li := range input.LineItems {
		totalAmount += math.Round((li.Quantity*li.UnitPrice)*100) / 100
	}

	now := time.Now().UTC().Format(time.RFC3339)

	err := transactions.WithinTx(context.Background(), r.db, func(tx *sql.Tx) error {
		// Verify PO number uniqueness
		var exists int
		err := tx.QueryRow(`SELECT COUNT(*) FROM purchase_orders WHERE po_number = ? AND deleted_at IS NULL`, input.PONumber).Scan(&exists)
		if err != nil {
			return err
		}
		if exists > 0 {
			return fmt.Errorf("purchase order number %q already exists", input.PONumber)
		}

		// Insert PO Header
		_, err = tx.Exec(`
			INSERT INTO purchase_orders (
				id, po_number, po_date, supplier_id, currency, exchange_rate, incoterm,
				payment_terms_preset, payment_terms_desc, total_amount, status,
				expected_delivery_date, notes, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			poID, input.PONumber, input.PODate, input.SupplierID, input.Currency, input.ExchangeRate, input.Incoterm,
			input.PaymentTermsPreset, input.PaymentTermsDesc, totalAmount, input.Status,
			input.ExpectedDeliveryDate, input.Notes, now, now,
		)
		if err != nil {
			return fmt.Errorf("insert purchase order: %w", err)
		}

		// Insert Line Items
		for _, li := range input.LineItems {
			lineID := uuid.New().String()
			lt := math.Round((li.Quantity*li.UnitPrice)*100) / 100
			_, err = tx.Exec(`
				INSERT INTO po_line_items (
					id, po_id, item_id, part_number, item_description, quantity,
					unit, unit_price, line_total, hsn_code, received_quantity
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0.0)`,
				lineID, poID, nullableString(li.ItemID), li.PartNumber, li.ItemDescription,
				li.Quantity, li.Unit, li.UnitPrice, lt, nullableString(li.HSNCode),
			)
			if err != nil {
				return fmt.Errorf("insert po line item: %w", err)
			}
		}

		// Generate / Insert Milestones
		milestones := generateMilestones(poID, totalAmount, input.PaymentTermsPreset, input.Milestones)
		for _, ms := range milestones {
			msID := uuid.New().String()
			msAmount := math.Round((totalAmount*ms.Percentage/100.0)*100) / 100
			_, err = tx.Exec(`
				INSERT INTO po_payment_milestones (
					id, po_id, sequence, milestone_name, stage_type, percentage,
					amount, paid_amount, due_date, status, notes
				) VALUES (?, ?, ?, ?, ?, ?, ?, 0.0, ?, 'PENDING', ?)`,
				msID, poID, ms.Sequence, ms.MilestoneName, ms.StageType, ms.Percentage,
				msAmount, nullableString(ms.DueDate), nullableString(ms.Notes),
			)
			if err != nil {
				return fmt.Errorf("insert po milestone: %w", err)
			}
		}

		return nil
	})
	if err != nil {
		return models.PurchaseOrder{}, err
	}

	return r.GetPurchaseOrderByID(poID)
}

func generateMilestones(poID string, totalAmount float64, preset string, custom []models.POMilestoneInput) []models.POMilestoneInput {
	if preset == "CUSTOM" && len(custom) > 0 {
		return custom
	}

	switch preset {
	case "40_40_20":
		return []models.POMilestoneInput{
			{Sequence: 1, MilestoneName: "40% Advance on PO Confirmation", StageType: "ADVANCE", Percentage: 40.0, Notes: "Payable upon formal order confirmation"},
			{Sequence: 2, MilestoneName: "40% Against Bill of Lading (BL) / Dispatch", StageType: "ON_DISPATCH", Percentage: 40.0, Notes: "Payable on provision of shipping documents & BL copy"},
			{Sequence: 3, MilestoneName: "20% on Factory Delivery & Inspection", StageType: "ON_DELIVERY", Percentage: 20.0, Notes: "Payable after physical arrival and QC clearance"},
		}
	case "30_30_40":
		return []models.POMilestoneInput{
			{Sequence: 1, MilestoneName: "30% Advance on PO Confirmation", StageType: "ADVANCE", Percentage: 30.0, Notes: "Payable on order confirmation"},
			{Sequence: 2, MilestoneName: "30% Against Bill of Lading (BL) / Dispatch", StageType: "ON_DISPATCH", Percentage: 30.0, Notes: "Payable on export BL copy"},
			{Sequence: 3, MilestoneName: "40% on Factory Delivery & Inspection", StageType: "ON_DELIVERY", Percentage: 40.0, Notes: "Payable after final acceptance"},
		}
	case "50_50":
		return []models.POMilestoneInput{
			{Sequence: 1, MilestoneName: "50% Advance on PO Confirmation", StageType: "ADVANCE", Percentage: 50.0, Notes: "Payable upon PO sign-off"},
			{Sequence: 2, MilestoneName: "50% on Bill of Lading (BL) / Delivery", StageType: "ON_DISPATCH", Percentage: 50.0, Notes: "Payable on shipping document dispatch"},
		}
	case "100_ADVANCE":
		fallthrough
	default:
		return []models.POMilestoneInput{
			{Sequence: 1, MilestoneName: "100% Full Advance Payment", StageType: "ADVANCE", Percentage: 100.0, Notes: "100% full advance before production/dispatch"},
		}
	}
}

// GetPurchaseOrderByID fetches a complete PO dossier with computed advances, lines, and milestones.
func (r *PaymentPORepository) GetPurchaseOrderByID(id string) (models.PurchaseOrder, error) {
	var po models.PurchaseOrder
	query := `
		SELECT po.id, po.po_number, po.po_date, po.supplier_id, COALESCE(sup.supplier_name, ''),
		       po.currency, po.exchange_rate, po.incoterm, po.payment_terms_preset,
		       po.payment_terms_desc, po.total_amount, po.status, COALESCE(po.expected_delivery_date, ''),
		       COALESCE(po.notes, ''), po.created_at, po.updated_at
		FROM purchase_orders po
		LEFT JOIN suppliers sup ON sup.id = po.supplier_id
		WHERE po.id = ? AND po.deleted_at IS NULL`

	err := r.db.QueryRow(query, id).Scan(
		&po.ID, &po.PONumber, &po.PODate, &po.SupplierID, &po.SupplierName,
		&po.Currency, &po.ExchangeRate, &po.Incoterm, &po.PaymentTermsPreset,
		&po.PaymentTermsDesc, &po.TotalAmount, &po.Status, &po.ExpectedDeliveryDate,
		&po.Notes, &po.CreatedAt, &po.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return models.PurchaseOrder{}, fmt.Errorf("purchase order %s not found", id)
		}
		return models.PurchaseOrder{}, fmt.Errorf("get purchase order: %w", err)
	}

// Fetch Milestones with derived paid amounts from active (DRAFT + PROCESSED) allocations
	msRows, err := r.db.Query(`
		SELECT pm.id, pm.po_id, pm.sequence, pm.milestone_name, pm.stage_type, pm.percentage,
		       pm.amount,
		       COALESCE((
		           SELECT SUM(pa.gross_amount)
		           FROM payment_allocations pa
		           JOIN payments p ON p.id = pa.payment_id
		           WHERE pa.po_milestone_id = pm.id
		             AND p.deleted_at IS NULL
		             AND p.status IN ('DRAFT', 'PROCESSED')
		       ), 0.0) AS derived_paid,
		       COALESCE(pm.due_date, ''), COALESCE(pm.notes, '')
		FROM po_payment_milestones pm
		WHERE pm.po_id = ?
		ORDER BY pm.sequence ASC`, id)
	if err != nil {
		return models.PurchaseOrder{}, fmt.Errorf("get po milestones: %w", err)
	}
	defer msRows.Close()

	for msRows.Next() {
		var ms models.POPaymentMilestone
		if err := msRows.Scan(
			&ms.ID, &ms.POID, &ms.Sequence, &ms.MilestoneName, &ms.StageType, &ms.Percentage,
			&ms.Amount, &ms.PaidAmount, &ms.DueDate, &ms.Notes,
		); err != nil {
			return models.PurchaseOrder{}, err
		}
		ms.PaidAmount = math.Round(ms.PaidAmount*100) / 100
		ms.BalanceAmount = math.Max(0, math.Round((ms.Amount-ms.PaidAmount)*100)/100)
		if ms.PaidAmount >= ms.Amount-0.01 && ms.Amount > 0 {
			ms.Status = "PAID"
		} else if ms.PaidAmount > 0.01 {
			ms.Status = "PARTIALLY_PAID"
		} else {
			ms.Status = "PENDING"
		}
		po.Milestones = append(po.Milestones, ms)

		if ms.StageType == "ADVANCE" {
			po.AdvanceRequired += ms.Amount
		}
	}
	msRows.Close()

	advPaid, totalPaid, derivedStatus, mErr := r.computePOPaymentSummary(r.db, po.ID, po.TotalAmount, po.Status)
	if mErr != nil {
		return models.PurchaseOrder{}, mErr
	}
	po.AdvancePaid = advPaid
	po.TotalPaid = totalPaid
	po.Status = derivedStatus
	po.AdvanceBalance = math.Max(0, math.Round((po.AdvanceRequired-po.AdvancePaid)*100)/100)
	po.TotalBalance = math.Max(0, math.Round((po.TotalAmount-po.TotalPaid)*100)/100)

	// Fetch Line Items
	liRows, err := r.db.Query(`
		SELECT id, po_id, COALESCE(item_id, ''), part_number, item_description,
		       quantity, unit, unit_price, line_total, COALESCE(hsn_code, ''),
		       received_quantity
		FROM po_line_items
		WHERE po_id = ? AND deleted_at IS NULL
		ORDER BY part_number ASC`, id)
	if err != nil {
		return models.PurchaseOrder{}, fmt.Errorf("get po line items: %w", err)
	}
	defer liRows.Close()

	advRatio := 0.0
	if po.TotalAmount > 0 {
		advRatio = po.AdvancePaid / po.TotalAmount
	}

	for liRows.Next() {
		var li models.POLineItem
		if err := liRows.Scan(
			&li.ID, &li.POID, &li.ItemID, &li.PartNumber, &li.ItemDescription,
			&li.Quantity, &li.Unit, &li.UnitPrice, &li.LineTotal, &li.HSNCode,
			&li.ReceivedQuantity,
		); err != nil {
			return models.PurchaseOrder{}, err
		}

		li.PendingQuantity = math.Max(0, li.Quantity-li.ReceivedQuantity)
		li.AdvanceCoveredQuantity = math.Round((li.Quantity*advRatio)*100) / 100
		li.AdvancePendingQuantity = math.Max(0, li.AdvanceCoveredQuantity-li.ReceivedQuantity)

		if li.ReceivedQuantity >= li.Quantity {
			li.FulfillmentStatus = "FULLY_RECEIVED"
		} else if li.ReceivedQuantity > 0 {
			li.FulfillmentStatus = "PARTIALLY_RECEIVED"
		} else {
			li.FulfillmentStatus = "AWAITING_SHIPMENT"
		}

		po.LineItems = append(po.LineItems, li)
	}

	return po, nil
}

// ListPurchaseOrders lists paginated purchase orders with search and filters.
func (r *PaymentPORepository) ListPurchaseOrders(req models.PurchaseOrderPageRequest) (models.PurchaseOrderPage, error) {
	if req.Page < 1 {
		req.Page = 1
	}
	if req.PageSize < 1 || req.PageSize > 100 {
		req.PageSize = 25
	}

	where := []string{"po.deleted_at IS NULL"}
	var args []any

	if q := strings.TrimSpace(req.Search); q != "" {
		like := "%" + q + "%"
		where = append(where, "(po.po_number LIKE ? OR sup.supplier_name LIKE ? OR po.notes LIKE ?)")
		args = append(args, like, like, like)
	}
	if s := strings.TrimSpace(req.SupplierID); s != "" {
		where = append(where, "po.supplier_id = ?")
		args = append(args, s)
	}
	if st := strings.TrimSpace(req.Status); st != "" {
		where = append(where, "po.status = ?")
		args = append(args, st)
	}

	whereClause := strings.Join(where, " AND ")

	var totalCount int
	countQuery := fmt.Sprintf(`
		SELECT COUNT(*)
		FROM purchase_orders po
		LEFT JOIN suppliers sup ON sup.id = po.supplier_id
		WHERE %s`, whereClause)
	if err := r.db.QueryRow(countQuery, args...).Scan(&totalCount); err != nil {
		return models.PurchaseOrderPage{}, fmt.Errorf("count purchase orders: %w", err)
	}

	offset := (req.Page - 1) * req.PageSize
	query := fmt.Sprintf(`
		SELECT po.id, po.po_number, po.po_date, po.supplier_id, COALESCE(sup.supplier_name, ''),
		       po.currency, po.exchange_rate, po.incoterm, po.payment_terms_preset,
		       po.payment_terms_desc, po.total_amount, po.status, COALESCE(po.expected_delivery_date, ''),
		       COALESCE(po.notes, ''), po.created_at, po.updated_at,
		       COALESCE((
		           SELECT SUM(pm.amount) FROM po_payment_milestones pm
		           WHERE pm.po_id = po.id AND pm.stage_type = 'ADVANCE'
		       ), 0.0) AS adv_required
		FROM purchase_orders po
		LEFT JOIN suppliers sup ON sup.id = po.supplier_id
		WHERE %s
		ORDER BY po.po_date DESC, po.po_number DESC
		LIMIT ? OFFSET ?`, whereClause)

	args = append(args, req.PageSize, offset)
	rows, err := r.db.Query(query, args...)
	if err != nil {
		return models.PurchaseOrderPage{}, fmt.Errorf("list purchase orders: %w", err)
	}
	defer rows.Close()

	var items []models.PurchaseOrder
	for rows.Next() {
		var po models.PurchaseOrder
		if err := rows.Scan(
			&po.ID, &po.PONumber, &po.PODate, &po.SupplierID, &po.SupplierName,
			&po.Currency, &po.ExchangeRate, &po.Incoterm, &po.PaymentTermsPreset,
			&po.PaymentTermsDesc, &po.TotalAmount, &po.Status, &po.ExpectedDeliveryDate,
			&po.Notes, &po.CreatedAt, &po.UpdatedAt,
			&po.AdvanceRequired,
		); err != nil {
			return models.PurchaseOrderPage{}, err
		}
		items = append(items, po)
	}
	rows.Close()

	for i := range items {
		po := &items[i]
		msRows, mErr := r.db.Query(`
			SELECT pm.id, pm.po_id, pm.sequence, pm.milestone_name, pm.stage_type, pm.percentage,
			       pm.amount,
			       COALESCE((
			           SELECT SUM(pa.gross_amount)
			           FROM payment_allocations pa
			           JOIN payments p ON p.id = pa.payment_id
			           WHERE pa.po_milestone_id = pm.id
			             AND p.deleted_at IS NULL
			             AND p.status IN ('DRAFT', 'PROCESSED')
			       ), 0.0) AS derived_paid,
			       COALESCE(pm.due_date, ''), COALESCE(pm.notes, '')
			FROM po_payment_milestones pm
			WHERE pm.po_id = ?
			ORDER BY pm.sequence ASC`, po.ID)
		if mErr != nil {
			return models.PurchaseOrderPage{}, fmt.Errorf("list po milestones: %w", mErr)
		}
		for msRows.Next() {
			var ms models.POPaymentMilestone
			if err := msRows.Scan(
				&ms.ID, &ms.POID, &ms.Sequence, &ms.MilestoneName, &ms.StageType, &ms.Percentage,
				&ms.Amount, &ms.PaidAmount, &ms.DueDate, &ms.Notes,
			); err != nil {
				msRows.Close()
				return models.PurchaseOrderPage{}, err
			}
			ms.PaidAmount = math.Round(ms.PaidAmount*100) / 100
			ms.BalanceAmount = math.Max(0, math.Round((ms.Amount-ms.PaidAmount)*100)/100)
			if ms.PaidAmount >= ms.Amount-0.01 && ms.Amount > 0 {
				ms.Status = "PAID"
			} else if ms.PaidAmount > 0.01 {
				ms.Status = "PARTIALLY_PAID"
			} else {
				ms.Status = "PENDING"
			}
			po.Milestones = append(po.Milestones, ms)
		}
		msRows.Close()

		advPaid, totalPaid, derivedStatus, sErr := r.computePOPaymentSummary(r.db, po.ID, po.TotalAmount, po.Status)
		if sErr != nil {
			return models.PurchaseOrderPage{}, sErr
		}
		po.AdvancePaid = advPaid
		po.TotalPaid = totalPaid
		po.Status = derivedStatus
		po.AdvanceBalance = math.Max(0, math.Round((po.AdvanceRequired-po.AdvancePaid)*100)/100)
		po.TotalBalance = math.Max(0, math.Round((po.TotalAmount-po.TotalPaid)*100)/100)
	}

	return models.PurchaseOrderPage{
		Items:      items,
		TotalCount: totalCount,
		Page:       req.Page,
		PageSize:   req.PageSize,
	}, nil
}

// DeletePurchaseOrder soft deletes a PO if no active (non-cancelled) payments have been processed against it.
func (r *PaymentPORepository) DeletePurchaseOrder(id, user string) error {
	var paymentCount int
	err := r.db.QueryRow(`
		SELECT COUNT(*)
		FROM payment_allocations pa
		JOIN payments p ON p.id = pa.payment_id
		WHERE pa.po_id = ? AND p.deleted_at IS NULL AND p.status != 'CANCELLED'`, id).Scan(&paymentCount)
	if err != nil {
		return fmt.Errorf("check po payments: %w", err)
	}
	if paymentCount > 0 {
		return errors.New("cannot delete purchase order: active payments/advances exist against this order")
	}

	now := time.Now().UTC().Format(time.RFC3339)
	res, err := r.db.Exec(`
		UPDATE purchase_orders
		SET deleted_at = ?, deleted_by = ?
		WHERE id = ? AND deleted_at IS NULL`, now, user, id)
	if err != nil {
		return fmt.Errorf("delete purchase order: %w", err)
	}
	aff, _ := res.RowsAffected()
	if aff == 0 {
		return errors.New("purchase order not found or already deleted")
	}
	return nil
}

type queryRower interface {
	QueryRow(query string, args ...any) *sql.Row
	Query(query string, args ...any) (*sql.Rows, error)
}

func normalizePaymentCurrency(raw string) string {
	c := strings.ToUpper(strings.TrimSpace(raw))
	switch c {
	case "EURO":
		return "EUR"
	case "â‚¹", "RS", "RS.":
		return "INR"
	default:
		return c
	}
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func (r *PaymentPORepository) computePOPaymentSummary(q queryRower, poID string, poTotal float64, baseStatus string) (advancePaid float64, totalPaid float64, status string, err error) {
	err = q.QueryRow(`
		SELECT COALESCE(SUM(pa.gross_amount), 0.0)
		FROM payment_allocations pa
		JOIN payments p ON p.id = pa.payment_id
		LEFT JOIN po_payment_milestones pm ON pm.id = pa.po_milestone_id
		WHERE pa.po_id = ?
		  AND p.deleted_at IS NULL
		  AND p.status IN ('DRAFT', 'PROCESSED')
		  AND (pa.invoice_id IS NULL OR pa.invoice_id = '')
		  AND (pm.stage_type = 'ADVANCE' OR ((pa.po_milestone_id IS NULL OR pa.po_milestone_id = '') AND p.payment_type = 'PO_ADVANCE'))`,
		poID).Scan(&advancePaid)
	if err != nil {
		return 0, 0, "", fmt.Errorf("compute po advance paid: %w", err)
	}

	var prePayments, invoiceDirectPaid float64
	err = q.QueryRow(`
		SELECT COALESCE(SUM(pa.gross_amount), 0.0)
		FROM payment_allocations pa
		JOIN payments p ON p.id = pa.payment_id
		WHERE pa.po_id = ?
		  AND (pa.invoice_id IS NULL OR pa.invoice_id = '')
		  AND p.deleted_at IS NULL
		  AND p.status IN ('DRAFT', 'PROCESSED')`,
		poID).Scan(&prePayments)
	if err != nil {
		return 0, 0, "", fmt.Errorf("compute po pre-payments: %w", err)
	}

	err = q.QueryRow(`
		SELECT COALESCE(SUM(pa.net_paid_amount + pa.deductions), 0.0)
		FROM payment_allocations pa
		JOIN payments p ON p.id = pa.payment_id
		JOIN invoices inv ON inv.id = pa.invoice_id
		LEFT JOIN shipments s ON s.id = inv.shipment_id
		WHERE COALESCE(NULLIF(inv.po_id, ''), NULLIF(s.po_id, '')) = ?
		  AND inv.deleted_at IS NULL
		  AND p.deleted_at IS NULL
		  AND p.status IN ('DRAFT', 'PROCESSED')`,
		poID).Scan(&invoiceDirectPaid)
	if err != nil {
		return 0, 0, "", fmt.Errorf("compute po invoice direct paid: %w", err)
	}

	advancePaid = round2(advancePaid)
	totalPaid = round2(prePayments + invoiceDirectPaid)
	status = baseStatus
	if status != "DRAFT" && status != "CANCELLED" && status != "COMPLETED" {
		if totalPaid >= poTotal-0.01 && poTotal > 0 {
			status = "FULLY_PAID"
		} else if totalPaid > 0.01 {
			status = "PARTIALLY_PAID"
		} else {
			status = "CONFIRMED"
		}
	}
	return advancePaid, totalPaid, status, nil
}

func (r *PaymentPORepository) nextPaymentVoucherNumber(tx *sql.Tx, paymentDate string) (string, error) {
	fyFrom := "04-01"
	_ = tx.QueryRow(`SELECT COALESCE(NULLIF(TRIM(financial_year_from), ''), '04-01') FROM company_profile LIMIT 1`).Scan(&fyFrom)
	startMonth := 4
	if parts := strings.Split(fyFrom, "-"); len(parts) >= 1 {
		var m int
		if _, err := fmt.Sscanf(parts[0], "%d", &m); err == nil && m >= 1 && m <= 12 {
			startMonth = m
		}
	}

	refDate := time.Now().UTC()
	if strings.TrimSpace(paymentDate) != "" {
		if parsed, err := time.Parse("2006-01-02", strings.TrimSpace(paymentDate)); err == nil {
			refDate = parsed
		}
	}

	fyStartYear := refDate.Year()
	if int(refDate.Month()) < startMonth {
		fyStartYear--
	}
	fyEndYear := fyStartYear + 1
	fyKey := fmt.Sprintf("%02d-%02d", fyStartYear%100, fyEndYear%100)

	now := time.Now().UTC().Format(time.RFC3339)
	_, err := tx.Exec(`
		INSERT INTO payment_voucher_counters (fy_key, last_seq, updated_at)
		VALUES (?, 1, ?)
		ON CONFLICT(fy_key) DO UPDATE SET
			last_seq = payment_voucher_counters.last_seq + 1,
			updated_at = excluded.updated_at`, fyKey, now)
	if err != nil {
		return "", fmt.Errorf("increment payment voucher counter: %w", err)
	}

	var seq int
	if err := tx.QueryRow(`SELECT last_seq FROM payment_voucher_counters WHERE fy_key = ?`, fyKey).Scan(&seq); err != nil {
		return "", fmt.Errorf("read payment voucher sequence: %w", err)
	}
	return fmt.Sprintf("PAY/%s/%04d", fyKey, seq), nil
}

func (r *PaymentPORepository) syncPOMilestonesAndStatus(tx *sql.Tx, poID, now string) error {
	msRows, err := tx.Query(`SELECT id, amount FROM po_payment_milestones WHERE po_id = ?`, poID)
	if err != nil {
		return err
	}
	type msRow struct {
		id  string
		amt float64
	}
	var list []msRow
	for msRows.Next() {
		var m msRow
		if err := msRows.Scan(&m.id, &m.amt); err != nil {
			msRows.Close()
			return err
		}
		list = append(list, m)
	}
	msRows.Close()

	for _, m := range list {
		var paid float64
		_ = tx.QueryRow(`
			SELECT COALESCE(SUM(pa.gross_amount), 0.0)
			FROM payment_allocations pa
			JOIN payments p ON p.id = pa.payment_id
			WHERE pa.po_milestone_id = ?
			  AND p.deleted_at IS NULL
			  AND p.status IN ('DRAFT', 'PROCESSED')`, m.id).Scan(&paid)
		paid = round2(paid)
		st := "PENDING"
		if paid >= m.amt-0.01 && m.amt > 0 {
			st = "PAID"
		} else if paid > 0.01 {
			st = "PARTIALLY_PAID"
		}
		if _, err := tx.Exec(`UPDATE po_payment_milestones SET paid_amount = ?, status = ? WHERE id = ?`, paid, st, m.id); err != nil {
			return err
		}
	}

	var poTotal float64
	var baseStatus string
	if err := tx.QueryRow(`SELECT total_amount, status FROM purchase_orders WHERE id = ?`, poID).Scan(&poTotal, &baseStatus); err == nil {
		_, _, newStatus, sErr := r.computePOPaymentSummary(tx, poID, poTotal, baseStatus)
		if sErr == nil && newStatus != baseStatus {
			_, _ = tx.Exec(`UPDATE purchase_orders SET status = ?, updated_at = ? WHERE id = ?`, newStatus, now, poID)
		}
	}
	return nil
}

// CreatePayment validates and creates a payment voucher, records allocations, and syncs PO/milestone status.
func (r *PaymentPORepository) CreatePayment(input models.PaymentInput, user string) (models.Payment, error) {
	if strings.TrimSpace(input.SupplierID) == "" {
		return models.Payment{}, errors.New("supplier is required")
	}
	if len(input.Allocations) == 0 {
		return models.Payment{}, errors.New("at least one payment allocation is required")
	}

	payType := strings.ToUpper(strings.TrimSpace(input.PaymentType))
	switch payType {
	case "PO_ADVANCE", "SINGLE_INVOICE", "MULTI_INVOICE_BATCH", "ADVANCE_ADJUSTMENT":
	default:
		return models.Payment{}, fmt.Errorf("invalid payment type %q", input.PaymentType)
	}

	payMode := strings.ToUpper(strings.TrimSpace(input.PaymentMode))
	if payMode == "" {
		payMode = "WIRE_TRANSFER"
	}

	currency := normalizePaymentCurrency(input.Currency)
	if currency == "" {
		currency = "USD"
	}

	exchangeRate := input.ExchangeRate
	if currency == "INR" {
		exchangeRate = 1.0
	} else if exchangeRate <= 0 {
		exchangeRate = 1.0
	}

	chargesBearer := strings.ToUpper(strings.TrimSpace(input.BankChargesBearer))
	if chargesBearer == "" {
		chargesBearer = "OUR"
	}
	if chargesBearer != "OUR" && chargesBearer != "SHA" && chargesBearer != "BEN" {
		return models.Payment{}, fmt.Errorf("invalid bank charges bearer %q", chargesBearer)
	}
	if input.BankChargesAmount < 0 {
		return models.Payment{}, errors.New("bank charges amount cannot be negative")
	}

	status := strings.ToUpper(strings.TrimSpace(input.Status))
	if status == "" {
		if payType != "ADVANCE_ADJUSTMENT" && strings.TrimSpace(input.ReferenceNumber) == "" {
			status = "DRAFT"
		} else {
			status = "PROCESSED"
		}
	}
	if status != "DRAFT" && status != "PROCESSED" {
		return models.Payment{}, fmt.Errorf("invalid initial payment status %q", status)
	}
	if payType != "ADVANCE_ADJUSTMENT" && strings.TrimSpace(input.ReferenceNumber) == "" {
		status = "DRAFT"
	}

	var inrEquivalent sql.NullFloat64
	if currency == "INR" {
		inrEquivalent = sql.NullFloat64{Float64: round2(input.TotalAmount), Valid: true}
	} else if exchangeRate > 0 && exchangeRate != 1.0 {
		inrEquivalent = sql.NullFloat64{Float64: round2(input.TotalAmount * exchangeRate), Valid: true}
	}

	paymentID := uuid.New().String()
	now := time.Now().UTC().Format(time.RFC3339)
	if strings.TrimSpace(input.PaymentDate) == "" {
		input.PaymentDate = time.Now().UTC().Format("2006-01-02")
	}

	// Hydrate bank name/account from selected company_bank_accounts if bankAccountId is provided
	if strings.TrimSpace(input.BankAccountID) != "" {
		var bName, bAcc string
		if bErr := r.db.QueryRow(`SELECT COALESCE(bank_name, ''), COALESCE(account_number, '') FROM company_bank_accounts WHERE id = ?`, strings.TrimSpace(input.BankAccountID)).Scan(&bName, &bAcc); bErr == nil {
			if strings.TrimSpace(bName) != "" {
				input.BankName = bName
			}
			if strings.TrimSpace(bAcc) != "" {
				input.BankAccountNo = bAcc
			}
		}
	}

	// Fetch supplier banking info if beneficiary fields are blank
	if strings.TrimSpace(input.BeneficiaryName) == "" {
		_ = r.db.QueryRow(`
			SELECT COALESCE(NULLIF(beneficiary_name, ''), supplier_name), COALESCE(bank_name, ''),
			       COALESCE(account_no, ''), COALESCE(swift_code, ''), COALESCE(iban, '')
			FROM suppliers WHERE id = ?`, input.SupplierID).Scan(
			&input.BeneficiaryName, &input.BeneficiaryBank, &input.BeneficiaryAccount,
			&input.BeneficiarySWIFT, &input.BeneficiaryIBAN,
		)
	}

	var voucherNum string
	err := transactions.WithinTx(context.Background(), r.db, func(tx *sql.Tx) error {
		invAdded := make(map[string]float64)
		poAdvUsed := make(map[string]float64)
		poPaidAdded := make(map[string]float64)
		msPaidAdded := make(map[string]float64)
		affectedPOs := make(map[string]bool)

		var sumNet, sumAdvAdj float64
		resolvedAllocs := make([]models.PaymentAllocationInput, len(input.Allocations))

		for i, alloc := range input.Allocations {
			if alloc.GrossAmount <= 0 {
				return fmt.Errorf("allocation %d: gross amount must be greater than zero", i+1)
			}
			if alloc.AdvanceAdjusted < 0 || alloc.Deductions < 0 {
				return fmt.Errorf("allocation %d: advance adjusted and deductions cannot be negative", i+1)
			}
			if alloc.AdvanceAdjusted+alloc.Deductions > alloc.GrossAmount+0.001 {
				return fmt.Errorf("allocation %d: advance adjusted + deductions (%.2f) cannot exceed gross amount (%.2f)",
					i+1, alloc.AdvanceAdjusted+alloc.Deductions, alloc.GrossAmount)
			}

			netPaid := round2(alloc.GrossAmount - alloc.AdvanceAdjusted - alloc.Deductions)
			sumNet += netPaid
			sumAdvAdj += alloc.AdvanceAdjusted
			resolved := alloc

			if strings.TrimSpace(alloc.InvoiceID) != "" {
				var invSupID, invCurrency, shipID, linkedPOID string
				var grossAmt float64
				err := tx.QueryRow(`
					SELECT s.supplier_id, s.invoice_currency, s.id,
					       COALESCE(NULLIF(inv.po_id, ''), NULLIF(s.po_id, ''), ''),
					       COALESCE((
					           SELECT SUM(ROUND(ili.quantity * ili.unit_price, inv.line_total_decimals))
					           FROM invoice_line_items ili
					           WHERE ili.invoice_id = inv.id AND ili.deleted_at IS NULL
					       ), s.invoice_value)
					FROM invoices inv
					JOIN shipments s ON s.id = inv.shipment_id
					WHERE inv.id = ? AND inv.deleted_at IS NULL AND s.deleted_at IS NULL`, alloc.InvoiceID).Scan(
					&invSupID, &invCurrency, &shipID, &linkedPOID, &grossAmt,
				)
				if err != nil {
					if errors.Is(err, sql.ErrNoRows) {
						return fmt.Errorf("invoice %q not found", alloc.InvoiceID)
					}
					return fmt.Errorf("validate invoice %q: %w", alloc.InvoiceID, err)
				}
				if invSupID != input.SupplierID {
					return fmt.Errorf("invoice %q belongs to a different supplier", alloc.InvoiceID)
				}
				if normalizePaymentCurrency(invCurrency) != currency {
					return fmt.Errorf("currency mismatch: payment is %s but invoice %q is %s", currency, alloc.InvoiceID, invCurrency)
				}

				var existingSettled float64
				_ = tx.QueryRow(`
					SELECT COALESCE(SUM(pa.gross_amount), 0.0)
					FROM payment_allocations pa
					JOIN payments p ON p.id = pa.payment_id
					WHERE pa.invoice_id = ?
					  AND p.deleted_at IS NULL
					  AND p.status IN ('DRAFT', 'PROCESSED')`, alloc.InvoiceID).Scan(&existingSettled)

				pending := math.Max(0, grossAmt-existingSettled-invAdded[alloc.InvoiceID])
				if alloc.GrossAmount > pending+0.01 {
					return fmt.Errorf("allocation exceeds pending invoice balance (requested %.2f, remaining %.2f)", alloc.GrossAmount, pending)
				}
				invAdded[alloc.InvoiceID] += alloc.GrossAmount

				if strings.TrimSpace(resolved.ShipmentID) == "" {
					resolved.ShipmentID = shipID
				}
				if strings.TrimSpace(resolved.POID) == "" && linkedPOID != "" {
					resolved.POID = linkedPOID
				}

				effPOID := strings.TrimSpace(resolved.POID)
				if alloc.AdvanceAdjusted > 0 {
					if effPOID == "" {
						return fmt.Errorf("cannot adjust PO advance on invoice %q without a linked purchase order", alloc.InvoiceID)
					}
					availAdv, aErr := r.availablePOAdvance(tx, effPOID)
					if aErr != nil {
						return aErr
					}
					remAdv := math.Max(0, availAdv-poAdvUsed[effPOID])
					if alloc.AdvanceAdjusted > remAdv+0.01 {
						return fmt.Errorf("advance adjustment (%.2f) exceeds available unadjusted PO advance (%.2f)", alloc.AdvanceAdjusted, remAdv)
					}
					poAdvUsed[effPOID] += alloc.AdvanceAdjusted
				}

				if effPOID != "" {
					var poTotal float64
					var poStatus string
					if pErr := tx.QueryRow(`SELECT total_amount, status FROM purchase_orders WHERE id = ? AND deleted_at IS NULL`, effPOID).Scan(&poTotal, &poStatus); pErr == nil && poStatus != "CANCELLED" {
						_, currentPOPaid, _, sErr := r.computePOPaymentSummary(tx, effPOID, poTotal, poStatus)
						if sErr != nil {
							return sErr
						}
						cashAndDeduct := netPaid + alloc.Deductions
						if currentPOPaid+poPaidAdded[effPOID]+cashAndDeduct > poTotal+0.01 {
							return fmt.Errorf("invoice settlement (%.2f) plus existing PO payments (%.2f) exceeds PO total (%.2f); adjust prior advance instead",
								cashAndDeduct, currentPOPaid+poPaidAdded[effPOID], poTotal)
						}
						poPaidAdded[effPOID] += cashAndDeduct
						affectedPOs[effPOID] = true
					}
				}
			} else if strings.TrimSpace(alloc.POID) != "" {
				var poSupID, poCurrency, poStatus string
				var poTotal float64
				err := tx.QueryRow(`
					SELECT supplier_id, currency, total_amount, status
					FROM purchase_orders
					WHERE id = ? AND deleted_at IS NULL`, alloc.POID).Scan(
					&poSupID, &poCurrency, &poTotal, &poStatus,
				)
				if err != nil {
					if errors.Is(err, sql.ErrNoRows) {
						return fmt.Errorf("purchase order %q not found", alloc.POID)
					}
					return fmt.Errorf("validate purchase order %q: %w", alloc.POID, err)
				}
				if poStatus == "CANCELLED" {
					return fmt.Errorf("cannot pay against cancelled purchase order %q", alloc.POID)
				}
				if poSupID != input.SupplierID {
					return fmt.Errorf("purchase order %q belongs to a different supplier", alloc.POID)
				}
				if normalizePaymentCurrency(poCurrency) != currency {
					return fmt.Errorf("currency mismatch: payment is %s but purchase order %q is %s", currency, alloc.POID, poCurrency)
				}

				_, currentPOPaid, _, sErr := r.computePOPaymentSummary(tx, alloc.POID, poTotal, poStatus)
				if sErr != nil {
					return sErr
				}
				if currentPOPaid+poPaidAdded[alloc.POID]+alloc.GrossAmount > poTotal+0.01 {
					return fmt.Errorf("payment exceeds remaining purchase order balance (requested %.2f, remaining %.2f)",
						alloc.GrossAmount, math.Max(0, poTotal-currentPOPaid-poPaidAdded[alloc.POID]))
				}

				msID := strings.TrimSpace(alloc.POMilestoneID)
				if msID == "" {
					msQuery := `
						SELECT pm.id, pm.amount,
						       COALESCE((
						           SELECT SUM(pa.gross_amount)
						           FROM payment_allocations pa
						           JOIN payments p ON p.id = pa.payment_id
						           WHERE pa.po_milestone_id = pm.id
						             AND p.deleted_at IS NULL
						             AND p.status IN ('DRAFT', 'PROCESSED')
						       ), 0.0) AS paid
						FROM po_payment_milestones pm
						WHERE pm.po_id = ?
						ORDER BY CASE WHEN ? = 'PO_ADVANCE' AND pm.stage_type = 'ADVANCE' THEN 0 ELSE 1 END, pm.sequence ASC`
					mRows, mErr := tx.Query(msQuery, alloc.POID, payType)
					if mErr != nil {
						return fmt.Errorf("resolve po milestone: %w", mErr)
					}
					var firstOpenID string
					var firstOpenRem float64
					for mRows.Next() {
						var id string
						var amt, paid float64
						if sErr := mRows.Scan(&id, &amt, &paid); sErr != nil {
							mRows.Close()
							return sErr
						}
						rem := math.Max(0, amt-paid-msPaidAdded[id])
						if rem > 0.01 {
							if firstOpenID == "" {
								firstOpenID = id
								firstOpenRem = rem
							}
							if rem >= alloc.GrossAmount-0.01 {
								msID = id
								break
							}
						}
					}
					mRows.Close()
					if msID == "" && firstOpenID != "" {
						return fmt.Errorf("payment (%.2f) exceeds remaining milestone balance (%.2f)", alloc.GrossAmount, firstOpenRem)
					}
					if msID == "" {
						return fmt.Errorf("no unpaid milestones remaining on purchase order %q", alloc.POID)
					}
					resolved.POMilestoneID = msID
				} else {
					var msPOID string
					var msAmt float64
					if err := tx.QueryRow(`SELECT po_id, amount FROM po_payment_milestones WHERE id = ?`, msID).Scan(&msPOID, &msAmt); err != nil {
						return fmt.Errorf("milestone %q not found", msID)
					}
					if msPOID != alloc.POID {
						return fmt.Errorf("milestone %q does not belong to purchase order %q", msID, alloc.POID)
					}
					var msPaid float64
					_ = tx.QueryRow(`
						SELECT COALESCE(SUM(pa.gross_amount), 0.0)
						FROM payment_allocations pa
						JOIN payments p ON p.id = pa.payment_id
						WHERE pa.po_milestone_id = ?
						  AND p.deleted_at IS NULL
						  AND p.status IN ('DRAFT', 'PROCESSED')`, msID).Scan(&msPaid)
					msRem := math.Max(0, msAmt-msPaid-msPaidAdded[msID])
					if alloc.GrossAmount > msRem+0.01 {
						return fmt.Errorf("payment (%.2f) exceeds remaining milestone balance (%.2f)", alloc.GrossAmount, msRem)
					}
				}

				msPaidAdded[resolved.POMilestoneID] += alloc.GrossAmount
				poPaidAdded[alloc.POID] += alloc.GrossAmount
				affectedPOs[alloc.POID] = true
			} else {
				return fmt.Errorf("allocation %d: must reference an invoice or purchase order", i+1)
			}

			resolvedAllocs[i] = resolved
		}

		sumNet = round2(sumNet)
		if payType == "ADVANCE_ADJUSTMENT" {
			if sumAdvAdj <= 0.01 {
				return errors.New("advance adjustment voucher requires positive advanceAdjusted amount")
			}
			if sumNet > 0.01 || math.Abs(input.TotalAmount) > 0.01 {
				return errors.New("zero-cash ADVANCE_ADJUSTMENT voucher must have totalAmount = 0 and net payable = 0")
			}
		} else {
			if input.TotalAmount <= 0 {
				return errors.New("total payment amount must be greater than zero")
			}
			if math.Abs(input.TotalAmount-sumNet) > 0.01 {
				return fmt.Errorf("total payment amount (%.2f) does not match sum of net allocations (%.2f)", input.TotalAmount, sumNet)
			}
		}

		var vErr error
		voucherNum, vErr = r.nextPaymentVoucherNumber(tx, input.PaymentDate)
		if vErr != nil {
			return vErr
		}

		approvedBy := ""
		if status == "PROCESSED" {
			approvedBy = user
		}

		_, err := tx.Exec(`
			INSERT INTO payments (
				id, voucher_number, payment_date, supplier_id, payment_type, payment_mode,
				currency, exchange_rate, inr_equivalent, total_amount,
				bank_account_id, bank_name, bank_account_no, reference_number, value_date,
				rbi_purpose_code, bank_charges_bearer, bank_charges_amount,
				beneficiary_name, beneficiary_bank, beneficiary_account, beneficiary_swift, beneficiary_iban,
				approval_batch_id, status, notes, created_by, prepared_by, approved_by, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			paymentID, voucherNum, input.PaymentDate, input.SupplierID, payType, payMode,
			currency, exchangeRate, inrEquivalent, round2(input.TotalAmount),
			nullableString(input.BankAccountID), input.BankName, input.BankAccountNo, input.ReferenceNumber, nullableString(input.ValueDate),
			input.RBIPurposeCode, chargesBearer, round2(input.BankChargesAmount),
			input.BeneficiaryName, input.BeneficiaryBank, input.BeneficiaryAccount, input.BeneficiarySWIFT, input.BeneficiaryIBAN,
			nullableString(input.ApprovalBatchID), status, input.Notes, user, user, approvedBy, now, now,
		)
		if err != nil {
			return fmt.Errorf("insert payment header: %w", err)
		}

		for _, alloc := range resolvedAllocs {
			allocID := uuid.New().String()
			netPaid := round2(alloc.GrossAmount - alloc.AdvanceAdjusted - alloc.Deductions)
			_, err = tx.Exec(`
				INSERT INTO payment_allocations (
					id, payment_id, po_id, po_milestone_id, invoice_id, shipment_id,
					gross_amount, advance_adjusted, deductions, net_paid_amount, notes
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				allocID, paymentID, nullableString(alloc.POID), nullableString(alloc.POMilestoneID),
				nullableString(alloc.InvoiceID), nullableString(alloc.ShipmentID),
				round2(alloc.GrossAmount), round2(alloc.AdvanceAdjusted), round2(alloc.Deductions), netPaid, alloc.Notes,
			)
			if err != nil {
				return fmt.Errorf("insert payment allocation: %w", err)
			}
		}

		for poID := range affectedPOs {
			if err := r.syncPOMilestonesAndStatus(tx, poID, now); err != nil {
				return fmt.Errorf("sync PO %s: %w", poID, err)
			}
		}

		return nil
	})
	if err != nil {
		return models.Payment{}, err
	}

	return r.GetPaymentByID(paymentID)
}

func (r *PaymentPORepository) availablePOAdvance(q queryRower, poID string) (float64, error) {
	var totalPrepaid, totalAdjusted float64
	if err := q.QueryRow(`
		SELECT COALESCE(SUM(pa.gross_amount), 0.0)
		FROM payment_allocations pa
		JOIN payments p ON p.id = pa.payment_id
		WHERE pa.po_id = ?
		  AND (pa.invoice_id IS NULL OR pa.invoice_id = '')
		  AND p.deleted_at IS NULL
		  AND p.status IN ('DRAFT', 'PROCESSED')`, poID).Scan(&totalPrepaid); err != nil {
		return 0, fmt.Errorf("query po prepayments: %w", err)
	}
	if err := q.QueryRow(`
		SELECT COALESCE(SUM(pa.advance_adjusted), 0.0)
		FROM payment_allocations pa
		JOIN payments p ON p.id = pa.payment_id
		JOIN invoices inv ON inv.id = pa.invoice_id
		LEFT JOIN shipments s ON s.id = inv.shipment_id
		WHERE COALESCE(NULLIF(inv.po_id, ''), NULLIF(s.po_id, '')) = ?
		  AND inv.deleted_at IS NULL
		  AND p.deleted_at IS NULL
		  AND p.status IN ('DRAFT', 'PROCESSED')`, poID).Scan(&totalAdjusted); err != nil {
		return 0, fmt.Errorf("query po adjusted advance: %w", err)
	}
	return math.Max(0, round2(totalPrepaid-totalAdjusted)), nil
}

// GetPaymentByID fetches a complete payment voucher with its allocations.
func (r *PaymentPORepository) GetPaymentByID(id string) (models.Payment, error) {
	var p models.Payment
	var inrEq sql.NullFloat64
	query := `
		SELECT p.id, p.voucher_number, p.payment_date, p.supplier_id, COALESCE(sup.supplier_name, ''),
		       p.payment_type, p.payment_mode, p.currency, p.exchange_rate, p.inr_equivalent, p.total_amount,
		       COALESCE(p.bank_account_id, ''), p.bank_name, p.bank_account_no, p.reference_number, COALESCE(p.value_date, ''),
		       COALESCE(p.rbi_purpose_code, ''), COALESCE(p.bank_charges_bearer, 'OUR'), COALESCE(p.bank_charges_amount, 0.0),
		       p.beneficiary_name, p.beneficiary_bank, p.beneficiary_account, p.beneficiary_swift, p.beneficiary_iban,
		       COALESCE(p.approval_batch_id, ''), p.status, COALESCE(p.notes, ''), COALESCE(p.created_by, ''),
		       COALESCE(p.prepared_by, ''), COALESCE(p.checked_by, ''), COALESCE(p.approved_by, ''),
		       COALESCE(p.cancelled_at, ''), COALESCE(p.cancelled_by, ''), COALESCE(p.cancel_reason, ''),
		       p.created_at, p.updated_at
		FROM payments p
		LEFT JOIN suppliers sup ON sup.id = p.supplier_id
		WHERE p.id = ? AND p.deleted_at IS NULL`

	err := r.db.QueryRow(query, id).Scan(
		&p.ID, &p.VoucherNumber, &p.PaymentDate, &p.SupplierID, &p.SupplierName,
		&p.PaymentType, &p.PaymentMode, &p.Currency, &p.ExchangeRate, &inrEq, &p.TotalAmount,
		&p.BankAccountID, &p.BankName, &p.BankAccountNo, &p.ReferenceNumber, &p.ValueDate,
		&p.RBIPurposeCode, &p.BankChargesBearer, &p.BankChargesAmount,
		&p.BeneficiaryName, &p.BeneficiaryBank, &p.BeneficiaryAccount, &p.BeneficiarySWIFT, &p.BeneficiaryIBAN,
		&p.ApprovalBatchID, &p.Status, &p.Notes, &p.CreatedBy,
		&p.PreparedBy, &p.CheckedBy, &p.ApprovedBy,
		&p.CancelledAt, &p.CancelledBy, &p.CancelReason,
		&p.CreatedAt, &p.UpdatedAt,
	)
	if err != nil {
		return models.Payment{}, fmt.Errorf("get payment by id: %w", err)
	}
	if inrEq.Valid {
		v := inrEq.Float64
		p.INREquivalent = &v
	}

	allocRows, err := r.db.Query(`
		SELECT pa.id, pa.payment_id, COALESCE(pa.po_id, ''), COALESCE(po.po_number, ''),
		       COALESCE(pa.po_milestone_id, ''), COALESCE(pm.milestone_name, ''),
		       COALESCE(pa.invoice_id, ''), COALESCE(s.invoice_number, ''),
		       COALESCE(pa.shipment_id, ''), pa.gross_amount, pa.advance_adjusted,
		       pa.deductions, pa.net_paid_amount, COALESCE(pa.notes, '')
		FROM payment_allocations pa
		LEFT JOIN purchase_orders po ON po.id = pa.po_id
		LEFT JOIN po_payment_milestones pm ON pm.id = pa.po_milestone_id
		LEFT JOIN invoices inv ON inv.id = pa.invoice_id
		LEFT JOIN shipments s ON s.id = COALESCE(NULLIF(inv.shipment_id, ''), NULLIF(pa.shipment_id, ''))
		WHERE pa.payment_id = ?`, id)
	if err != nil {
		return models.Payment{}, fmt.Errorf("get payment allocations: %w", err)
	}
	defer allocRows.Close()

	for allocRows.Next() {
		var a models.PaymentAllocation
		if err := allocRows.Scan(
			&a.ID, &a.PaymentID, &a.POID, &a.PONumber, &a.POMilestoneID, &a.MilestoneName,
			&a.InvoiceID, &a.InvoiceNumber, &a.ShipmentID, &a.GrossAmount, &a.AdvanceAdjusted,
			&a.Deductions, &a.NetPaidAmount, &a.Notes,
		); err != nil {
			return models.Payment{}, err
		}
		p.Allocations = append(p.Allocations, a)
	}

	return p, nil
}

func buildPaymentsWhereClause(req models.PaymentPageRequest) (string, []any) {
	where := []string{"p.deleted_at IS NULL"}
	var args []any

	if q := strings.TrimSpace(req.Search); q != "" {
		like := "%" + q + "%"
		where = append(where, "(p.voucher_number LIKE ? OR p.reference_number LIKE ? OR sup.supplier_name LIKE ? OR p.notes LIKE ?)")
		args = append(args, like, like, like, like)
	}
	if s := strings.TrimSpace(req.SupplierID); s != "" {
		where = append(where, "p.supplier_id = ?")
		args = append(args, s)
	}
	if t := strings.TrimSpace(req.PaymentType); t != "" {
		where = append(where, "p.payment_type = ?")
		args = append(args, t)
	}
	if st := strings.TrimSpace(req.Status); st != "" {
		where = append(where, "p.status = ?")
		args = append(args, st)
	}
	if cur := normalizePaymentCurrency(req.Currency); cur != "" {
		where = append(where, "CASE WHEN UPPER(TRIM(p.currency)) = 'EURO' THEN 'EUR' ELSE UPPER(TRIM(p.currency)) END = ?")
		args = append(args, cur)
	}
	if sd := strings.TrimSpace(req.StartDate); sd != "" {
		where = append(where, "p.payment_date >= ?")
		args = append(args, sd)
	}
	if ed := strings.TrimSpace(req.EndDate); ed != "" {
		where = append(where, "p.payment_date <= ?")
		args = append(args, ed)
	}

	return strings.Join(where, " AND "), args
}

// ListPayments returns paginated payment records.
func (r *PaymentPORepository) ListPayments(req models.PaymentPageRequest) (models.PaymentPage, error) {
	if req.Page < 1 {
		req.Page = 1
	}
	if req.PageSize < 1 || req.PageSize > 100 {
		req.PageSize = 25
	}

	whereClause, args := buildPaymentsWhereClause(req)

	var totalCount int
	countQuery := fmt.Sprintf(`
		SELECT COUNT(*)
		FROM payments p
		LEFT JOIN suppliers sup ON sup.id = p.supplier_id
		WHERE %s`, whereClause)
	if err := r.db.QueryRow(countQuery, args...).Scan(&totalCount); err != nil {
		return models.PaymentPage{}, fmt.Errorf("count payments: %w", err)
	}

	offset := (req.Page - 1) * req.PageSize
	query := fmt.Sprintf(`
		SELECT p.id, p.voucher_number, p.payment_date, p.supplier_id, COALESCE(sup.supplier_name, ''),
		       p.payment_type, p.payment_mode, p.currency, p.exchange_rate, p.inr_equivalent, p.total_amount,
		       COALESCE(p.bank_account_id, ''), p.bank_name, p.bank_account_no, p.reference_number, COALESCE(p.value_date, ''),
		       COALESCE(p.rbi_purpose_code, ''), COALESCE(p.bank_charges_bearer, 'OUR'), COALESCE(p.bank_charges_amount, 0.0),
		       p.beneficiary_name, p.beneficiary_bank, p.beneficiary_account, p.beneficiary_swift, p.beneficiary_iban,
		       COALESCE(p.approval_batch_id, ''), p.status, COALESCE(p.notes, ''), COALESCE(p.created_by, ''),
		       COALESCE(p.prepared_by, ''), COALESCE(p.checked_by, ''), COALESCE(p.approved_by, ''),
		       COALESCE(p.cancelled_at, ''), COALESCE(p.cancelled_by, ''), COALESCE(p.cancel_reason, ''),
		       p.created_at, p.updated_at
		FROM payments p
		LEFT JOIN suppliers sup ON sup.id = p.supplier_id
		WHERE %s
		ORDER BY p.payment_date DESC, p.voucher_number DESC
		LIMIT ? OFFSET ?`, whereClause)

	args = append(args, req.PageSize, offset)
	rows, err := r.db.Query(query, args...)
	if err != nil {
		return models.PaymentPage{}, fmt.Errorf("list payments: %w", err)
	}
	defer rows.Close()

	var items []models.Payment
	for rows.Next() {
		var p models.Payment
		var inrEq sql.NullFloat64
		if err := rows.Scan(
			&p.ID, &p.VoucherNumber, &p.PaymentDate, &p.SupplierID, &p.SupplierName,
			&p.PaymentType, &p.PaymentMode, &p.Currency, &p.ExchangeRate, &inrEq, &p.TotalAmount,
			&p.BankAccountID, &p.BankName, &p.BankAccountNo, &p.ReferenceNumber, &p.ValueDate,
			&p.RBIPurposeCode, &p.BankChargesBearer, &p.BankChargesAmount,
			&p.BeneficiaryName, &p.BeneficiaryBank, &p.BeneficiaryAccount, &p.BeneficiarySWIFT, &p.BeneficiaryIBAN,
			&p.ApprovalBatchID, &p.Status, &p.Notes, &p.CreatedBy,
			&p.PreparedBy, &p.CheckedBy, &p.ApprovedBy,
			&p.CancelledAt, &p.CancelledBy, &p.CancelReason,
			&p.CreatedAt, &p.UpdatedAt,
		); err != nil {
			return models.PaymentPage{}, err
		}
		if inrEq.Valid {
			v := inrEq.Float64
			p.INREquivalent = &v
		}
		items = append(items, p)
	}

	return models.PaymentPage{
		Items:      items,
		TotalCount: totalCount,
		Page:       req.Page,
		PageSize:   req.PageSize,
	}, nil
}

// ListAllPaymentsForRegister returns all matching payment vouchers (up to 5000) for Payment Register export.
func (r *PaymentPORepository) ListAllPaymentsForRegister(req models.PaymentPageRequest) ([]models.Payment, error) {
	req.Page = 1
	req.PageSize = 5000
	whereClause, args := buildPaymentsWhereClause(req)
	query := fmt.Sprintf(`
		SELECT p.id, p.voucher_number, p.payment_date, p.supplier_id, COALESCE(sup.supplier_name, ''),
		       p.payment_type, p.payment_mode, p.currency, p.exchange_rate, p.inr_equivalent, p.total_amount,
		       COALESCE(p.bank_account_id, ''), p.bank_name, p.bank_account_no, p.reference_number, COALESCE(p.value_date, ''),
		       COALESCE(p.rbi_purpose_code, ''), COALESCE(p.bank_charges_bearer, 'OUR'), COALESCE(p.bank_charges_amount, 0.0),
		       p.beneficiary_name, p.beneficiary_bank, p.beneficiary_account, p.beneficiary_swift, p.beneficiary_iban,
		       COALESCE(p.approval_batch_id, ''), p.status, COALESCE(p.notes, ''), COALESCE(p.created_by, ''),
		       COALESCE(p.prepared_by, ''), COALESCE(p.checked_by, ''), COALESCE(p.approved_by, ''),
		       COALESCE(p.cancelled_at, ''), COALESCE(p.cancelled_by, ''), COALESCE(p.cancel_reason, ''),
		       p.created_at, p.updated_at
		FROM payments p
		LEFT JOIN suppliers sup ON sup.id = p.supplier_id
		WHERE %s
		ORDER BY p.payment_date DESC, p.voucher_number DESC
		LIMIT 5000`, whereClause)

	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("list payments for register: %w", err)
	}
	defer rows.Close()

	var items []models.Payment
	for rows.Next() {
		var p models.Payment
		var inrEq sql.NullFloat64
		if err := rows.Scan(
			&p.ID, &p.VoucherNumber, &p.PaymentDate, &p.SupplierID, &p.SupplierName,
			&p.PaymentType, &p.PaymentMode, &p.Currency, &p.ExchangeRate, &inrEq, &p.TotalAmount,
			&p.BankAccountID, &p.BankName, &p.BankAccountNo, &p.ReferenceNumber, &p.ValueDate,
			&p.RBIPurposeCode, &p.BankChargesBearer, &p.BankChargesAmount,
			&p.BeneficiaryName, &p.BeneficiaryBank, &p.BeneficiaryAccount, &p.BeneficiarySWIFT, &p.BeneficiaryIBAN,
			&p.ApprovalBatchID, &p.Status, &p.Notes, &p.CreatedBy,
			&p.PreparedBy, &p.CheckedBy, &p.ApprovedBy,
			&p.CancelledAt, &p.CancelledBy, &p.CancelReason,
			&p.CreatedAt, &p.UpdatedAt,
		); err != nil {
			return nil, err
		}
		if inrEq.Valid {
			v := inrEq.Float64
			p.INREquivalent = &v
		}
		items = append(items, p)
	}
	return items, nil
}

// InsertPaymentAttachment records a stored payment attachment metadata row.
func (r *PaymentPORepository) InsertPaymentAttachment(att models.PaymentAttachment) error {
	_, err := r.db.Exec(`
		INSERT INTO payment_attachments (
			id, payment_id, doc_type, file_name, file_path, mime_type, file_size, uploaded_by, uploaded_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		att.ID, att.PaymentID, att.DocType, att.FileName, att.FilePath, att.MimeType, att.FileSize, att.UploadedBy, att.UploadedAt,
	)
	return err
}

// ListPaymentAttachments lists all attachments for a payment voucher.
func (r *PaymentPORepository) ListPaymentAttachments(paymentID string) ([]models.PaymentAttachment, error) {
	rows, err := r.db.Query(`
		SELECT id, payment_id, doc_type, file_name, file_path, mime_type, file_size, uploaded_by, uploaded_at
		FROM payment_attachments
		WHERE payment_id = ?
		ORDER BY uploaded_at DESC`, strings.TrimSpace(paymentID))
	if err != nil {
		return nil, fmt.Errorf("list payment attachments: %w", err)
	}
	defer rows.Close()

	var out []models.PaymentAttachment
	for rows.Next() {
		var a models.PaymentAttachment
		if err := rows.Scan(
			&a.ID, &a.PaymentID, &a.DocType, &a.FileName, &a.FilePath, &a.MimeType, &a.FileSize, &a.UploadedBy, &a.UploadedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, nil
}

// GetPaymentAttachmentByID fetches a single attachment record.
func (r *PaymentPORepository) GetPaymentAttachmentByID(id string) (models.PaymentAttachment, error) {
	var a models.PaymentAttachment
	err := r.db.QueryRow(`
		SELECT id, payment_id, doc_type, file_name, file_path, mime_type, file_size, uploaded_by, uploaded_at
		FROM payment_attachments WHERE id = ?`, strings.TrimSpace(id)).Scan(
		&a.ID, &a.PaymentID, &a.DocType, &a.FileName, &a.FilePath, &a.MimeType, &a.FileSize, &a.UploadedBy, &a.UploadedAt,
	)
	if err != nil {
		return models.PaymentAttachment{}, fmt.Errorf("get payment attachment: %w", err)
	}
	return a, nil
}

// DeletePaymentAttachment deletes an attachment metadata row.
func (r *PaymentPORepository) DeletePaymentAttachment(id string) error {
	res, err := r.db.Exec(`DELETE FROM payment_attachments WHERE id = ?`, strings.TrimSpace(id))
	if err != nil {
		return err
	}
	aff, _ := res.RowsAffected()
	if aff == 0 {
		return fmt.Errorf("attachment %q not found", id)
	}
	return nil
}

// ListInvoicePaymentCandidates returns outstanding commercial invoices ready for payment allocation,
// excluding cancelled shipments, non-payment categories (e.g. Sample, FOC), and manually excluded shipments.
func (r *PaymentPORepository) ListInvoicePaymentCandidates(supplierID string) ([]models.InvoicePaymentCandidate, error) {
	return r.ListInvoicePaymentCandidatesWithOptions(supplierID, false)
}

// ListInvoicePaymentCandidatesWithOptions returns outstanding commercial invoices ready for payment allocation.
// When includeExcluded is true, non-payment sample/FOC and manually excluded shipments are returned flagged
// with IsPaymentExcluded and ExclusionReason. Cancelled shipments are always excluded.
func (r *PaymentPORepository) ListInvoicePaymentCandidatesWithOptions(supplierID string, includeExcluded bool) ([]models.InvoicePaymentCandidate, error) {
	excludedCats, err := LoadPaymentExcludedCategories(r.db)
	if err != nil {
		return nil, err
	}
	excludedCatSet := BuildPaymentExcludedCategorySet(excludedCats)

	where := []string{
		"inv.deleted_at IS NULL",
		"s.deleted_at IS NULL",
		"LOWER(TRIM(COALESCE(s.status, ''))) <> 'cancelled'",
	}
	var args []any

	if s := strings.TrimSpace(supplierID); s != "" {
		where = append(where, "s.supplier_id = ?")
		args = append(args, s)
	}

	whereClause := strings.Join(where, " AND ")
	query := fmt.Sprintf(`
		SELECT inv.id, s.id, s.supplier_id, COALESCE(sup.supplier_name, ''),
		       s.invoice_number, s.invoice_date, s.invoice_currency,
		       COALESCE((
		           SELECT SUM(ROUND(ili.quantity * ili.unit_price, inv.line_total_decimals))
		           FROM invoice_line_items ili
		           WHERE ili.invoice_id = inv.id AND ili.deleted_at IS NULL
		       ), s.invoice_value) AS gross_amount,
		       COALESCE((
		           SELECT SUM(pa.gross_amount)
		           FROM payment_allocations pa
		           JOIN payments p ON p.id = pa.payment_id
		           WHERE pa.invoice_id = inv.id AND p.deleted_at IS NULL AND p.status = 'PROCESSED'
		       ), 0.0) AS already_paid,
		       COALESCE((
		           SELECT SUM(pa.gross_amount)
		           FROM payment_allocations pa
		           JOIN payments p ON p.id = pa.payment_id
		           WHERE pa.invoice_id = inv.id AND p.deleted_at IS NULL AND p.status = 'DRAFT'
		       ), 0.0) AS draft_reserved,
		       COALESCE((
		           SELECT SUM(pa.advance_adjusted)
		           FROM payment_allocations pa
		           JOIN payments p ON p.id = pa.payment_id
		           WHERE pa.invoice_id = inv.id AND p.deleted_at IS NULL AND p.status IN ('DRAFT', 'PROCESSED')
		       ), 0.0) AS advance_adjusted,
		       COALESCE(po.id, ''),
		       COALESCE(po.po_number, ''),
		       COALESCE(po.payment_terms_desc, ''),
		       COALESCE(sup.default_payment_terms_days, 30),
		       COALESCE(s.status, ''),
		       COALESCE(s.bl_awb_number, ''),
		       COALESCE(bd.be_number, ''),
		       COALESCE(s.goods_category, ''),
		       s.payment_report_excluded
		FROM invoices inv
		JOIN shipments s ON s.id = inv.shipment_id
		LEFT JOIN suppliers sup ON sup.id = s.supplier_id
		LEFT JOIN purchase_orders po ON po.id = COALESCE(NULLIF(inv.po_id, ''), NULLIF(s.po_id, '')) AND po.deleted_at IS NULL
		LEFT JOIN boe_details bd ON bd.id = s.boe_id
		WHERE %s
		ORDER BY s.invoice_date ASC`, whereClause)

	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("list invoice candidates: %w", err)
	}
	defer rows.Close()

	now := time.Now().UTC()
	var candidates []models.InvoicePaymentCandidate
	poAdvCache := make(map[string]float64)

	for rows.Next() {
		var c models.InvoicePaymentCandidate
		var poTermsDesc string
		var supTermDays int
		var goodsCategory string
		var paymentReportExcluded sql.NullInt64
		if err := rows.Scan(
			&c.InvoiceID, &c.ShipmentID, &c.SupplierID, &c.SupplierName,
			&c.InvoiceNumber, &c.InvoiceDate, &c.Currency, &c.GrossAmount,
			&c.AlreadyPaid, &c.DraftReserved, &c.AdvanceAdjusted,
			&c.LinkedPOID, &c.LinkedPONumber, &poTermsDesc, &supTermDays,
			&c.ShipmentStatus, &c.BLAWBNumber, &c.BOENumber,
			&goodsCategory, &paymentReportExcluded,
		); err != nil {
			return nil, err
		}

		excluded, _, reason, _ := EvaluateShipmentPaymentExclusion(goodsCategory, paymentReportExcluded, excludedCatSet)
		if excluded && !includeExcluded {
			continue
		}
		c.GoodsCategory = strings.TrimSpace(goodsCategory)
		c.IsPaymentExcluded = excluded
		c.ExclusionReason = reason

		c.Currency = normalizePaymentCurrency(c.Currency)
		c.PendingBalance = math.Max(0, round2(c.GrossAmount-c.AlreadyPaid-c.DraftReserved))
		if c.PendingBalance <= 0.01 {
			continue
		}

		if supTermDays <= 0 {
			supTermDays = 30
		}
		c.PaymentTerm = fmt.Sprintf("Net %d Days", supTermDays)
		if strings.TrimSpace(poTermsDesc) != "" {
			c.PaymentTerm = poTermsDesc
		}
		if invTime, pErr := time.Parse("2006-01-02", c.InvoiceDate); pErr == nil {
			due := invTime.AddDate(0, 0, supTermDays)
			c.DueDate = due.Format("2006-01-02")
			diff := int(now.Sub(due).Hours() / 24)
			if diff > 0 {
				c.DaysOverdue = diff
				c.IsOverdue = true
			}
		}

		candidates = append(candidates, c)
	}
	rows.Close()

	for i := range candidates {
		poID := candidates[i].LinkedPOID
		if poID == "" {
			continue
		}
		avail, ok := poAdvCache[poID]
		if !ok {
			var err error
			avail, err = r.availablePOAdvance(r.db, poID)
			if err != nil {
				return nil, err
			}
			poAdvCache[poID] = avail
		}
		candidates[i].AvailablePOAdvance = avail
	}

	return candidates, nil
}

// GetAdvanceReconciliation calculates variance and matching between PO advance payments and commercial invoices.
func (r *PaymentPORepository) GetAdvanceReconciliation(supplierID string) ([]models.AdvanceReconciliationSummary, error) {
	where := []string{"po.deleted_at IS NULL"}
	var args []any

	if s := strings.TrimSpace(supplierID); s != "" {
		where = append(where, "po.supplier_id = ?")
		args = append(args, s)
	}

	whereClause := strings.Join(where, " AND ")
	query := fmt.Sprintf(`
		SELECT po.id, po.po_number, po.po_date, po.supplier_id, COALESCE(sup.supplier_name, ''),
		       po.currency, po.total_amount,
		       COALESCE((
		           SELECT SUM(pm.amount) FROM po_payment_milestones pm
		           WHERE pm.po_id = po.id AND pm.stage_type = 'ADVANCE'
		       ), 0.0) AS adv_required,
		       COALESCE((
		           SELECT SUM(pa.gross_amount)
		           FROM payment_allocations pa
		           JOIN payments p ON p.id = pa.payment_id
		           WHERE pa.po_id = po.id
		             AND (pa.invoice_id IS NULL OR pa.invoice_id = '')
		             AND p.deleted_at IS NULL
		             AND p.status IN ('DRAFT', 'PROCESSED')
		       ), 0.0) AS adv_paid
		FROM purchase_orders po
		LEFT JOIN suppliers sup ON sup.id = po.supplier_id
		WHERE %s
		ORDER BY po.po_date DESC`, whereClause)

	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("reconciliation query: %w", err)
	}
	defer rows.Close()

	var summaries []models.AdvanceReconciliationSummary

	for rows.Next() {
		var s models.AdvanceReconciliationSummary
		if err := rows.Scan(
			&s.POID, &s.PONumber, &s.PODate, &s.SupplierID, &s.SupplierName,
			&s.Currency, &s.POTotalAmount, &s.AdvanceRequired, &s.AdvancePaidAmount,
		); err != nil {
			return nil, err
		}
		s.Currency = normalizePaymentCurrency(s.Currency)
		s.AdvanceBalance = math.Max(0, round2(s.AdvanceRequired-s.AdvancePaidAmount))
		summaries = append(summaries, s)
	}
	rows.Close()

	// Fetch linked invoices sequentially for each PO after closing the outer query
	for i := range summaries {
		s := &summaries[i]
		invRows, iErr := r.db.Query(`
			SELECT inv.id, s.id, s.invoice_number, s.invoice_date,
			       COALESCE((
			           SELECT SUM(ROUND(ili.quantity * ili.unit_price, inv.line_total_decimals))
			           FROM invoice_line_items ili
			           WHERE ili.invoice_id = inv.id AND ili.deleted_at IS NULL
			       ), s.invoice_value) AS inv_val,
			       s.invoice_currency,
			       COALESCE((
			           SELECT SUM(pa.advance_adjusted)
			           FROM payment_allocations pa
			           JOIN payments p ON p.id = pa.payment_id
			           WHERE pa.invoice_id = inv.id
			             AND p.deleted_at IS NULL
			             AND p.status IN ('DRAFT', 'PROCESSED')
			       ), 0.0) AS adv_alloc,
			       COALESCE((
			           SELECT SUM(pa.net_paid_amount + pa.deductions)
			           FROM payment_allocations pa
			           JOIN payments p ON p.id = pa.payment_id
			           WHERE pa.invoice_id = inv.id
			             AND p.deleted_at IS NULL
			             AND p.status IN ('DRAFT', 'PROCESSED')
			       ), 0.0) AS direct_paid
			FROM invoices inv
			JOIN shipments s ON s.id = inv.shipment_id
			WHERE (s.po_id = ? OR inv.po_id = ?) AND inv.deleted_at IS NULL AND s.deleted_at IS NULL
			ORDER BY s.invoice_date ASC`, s.POID, s.POID)
		var totalDirectPaid, totalBalanceRemaining float64
		if iErr == nil {
			for invRows.Next() {
				var item models.ReconciledInvoiceItem
				if err := invRows.Scan(
					&item.InvoiceID, &item.ShipmentID, &item.InvoiceNumber, &item.InvoiceDate,
					&item.InvoiceValue, &item.Currency, &item.AdvanceAllocated, &item.DirectPaid,
				); err == nil {
					item.Currency = normalizePaymentCurrency(item.Currency)
					item.BalanceRemaining = math.Max(0, round2(item.InvoiceValue-item.DirectPaid-item.AdvanceAllocated))
					if item.BalanceRemaining <= 0.01 {
						item.Status = "SETTLED"
					} else {
						item.Status = "PENDING_BALANCE"
					}
					s.Invoices = append(s.Invoices, item)
					s.TotalInvoicedAmount += item.InvoiceValue
					s.AdvanceAdjustedAmount += item.AdvanceAllocated
					totalDirectPaid += item.DirectPaid
					totalBalanceRemaining += item.BalanceRemaining
				}
			}
			invRows.Close()
		}

		s.TotalInvoicedAmount = round2(s.TotalInvoicedAmount)
		s.AdvanceAdjustedAmount = round2(s.AdvanceAdjustedAmount)
		s.UnadjustedAdvance = math.Max(0, round2(s.AdvancePaidAmount-s.AdvanceAdjustedAmount))

		totalSettled := round2(s.AdvancePaidAmount + totalDirectPaid)
		s.VarianceAmount = round2(totalSettled - s.TotalInvoicedAmount)

		if len(s.Invoices) == 0 {
			s.VarianceType = "AWAITING_INVOICE"
			s.ReconciliationStatus = "PENDING_INVOICE"
		} else if totalBalanceRemaining <= 0.01 && s.UnadjustedAdvance <= 0.01 {
			s.VarianceAmount = 0
			s.VarianceType = "MATCHED"
			s.ReconciliationStatus = "FULLY_RECONCILED"
		} else if s.UnadjustedAdvance > 0.01 && totalBalanceRemaining <= 0.01 {
			s.VarianceAmount = s.UnadjustedAdvance
			s.VarianceType = "UNDER_INVOICED"
			s.ReconciliationStatus = "DISCREPANCY"
		} else if s.VarianceAmount > 0.01 {
			s.VarianceType = "UNDER_INVOICED"
			s.ReconciliationStatus = "DISCREPANCY"
		} else {
			s.VarianceType = "OVER_INVOICED"
			s.ReconciliationStatus = "PARTIALLY_RECONCILED"
		}
	}

	return summaries, nil
}

// LinkInvoiceToPO connects an invoice and its shipment to a purchase order.
func (r *PaymentPORepository) LinkInvoiceToPO(invoiceID, poID string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	return transactions.WithinTx(context.Background(), r.db, func(tx *sql.Tx) error {
		var shipmentID string
		err := tx.QueryRow(`SELECT shipment_id FROM invoices WHERE id = ?`, invoiceID).Scan(&shipmentID)
		if err != nil {
			return fmt.Errorf("find invoice: %w", err)
		}

		_, err = tx.Exec(`UPDATE invoices SET po_id = ? WHERE id = ?`, nullableString(poID), invoiceID)
		if err != nil {
			return fmt.Errorf("update invoice po_id: %w", err)
		}

		_, err = tx.Exec(`UPDATE shipments SET po_id = ? WHERE id = ?`, nullableString(poID), shipmentID)
		if err != nil {
			return fmt.Errorf("update shipment po_id: %w", err)
		}

		// Also check if any line items match
		_, _ = tx.Exec(`
			UPDATE invoice_line_items
			SET po_line_item_id = (
				SELECT pli.id FROM po_line_items pli
				WHERE pli.po_id = ? AND (pli.item_id = invoice_line_items.item_id OR pli.part_number = (
					SELECT part_number FROM items WHERE items.id = invoice_line_items.item_id
				))
				LIMIT 1
			)
			WHERE invoice_id = ? AND po_line_item_id IS NULL`, poID, invoiceID)

		_ = now
		return nil
	})
}

// GetMaterialTracking returns line-item advance-paid vs received quantity tracking.
func (r *PaymentPORepository) GetMaterialTracking(supplierID, search string) ([]models.MaterialTrackingItem, models.MaterialTrackingSummary, error) {
	where := []string{"po.deleted_at IS NULL", "pli.deleted_at IS NULL"}
	var args []any

	if s := strings.TrimSpace(supplierID); s != "" {
		where = append(where, "po.supplier_id = ?")
		args = append(args, s)
	}
	if q := strings.TrimSpace(search); q != "" {
		like := "%" + q + "%"
		where = append(where, "(pli.part_number LIKE ? OR pli.item_description LIKE ? OR po.po_number LIKE ?)")
		args = append(args, like, like, like)
	}

	whereClause := strings.Join(where, " AND ")
	query := fmt.Sprintf(`
		SELECT pli.id, po.id, po.po_number, po.po_date, po.supplier_id, COALESCE(sup.supplier_name, ''),
		       po.currency, pli.part_number, pli.item_description, pli.unit, pli.unit_price,
		       pli.quantity, pli.line_total, pli.received_quantity,
		       COALESCE(po.expected_delivery_date, ''),
		       po.total_amount,
		       COALESCE((
		           SELECT SUM(pm.paid_amount) FROM po_payment_milestones pm
		           WHERE pm.po_id = po.id AND pm.stage_type = 'ADVANCE'
		       ), 0.0) AS adv_paid
		FROM po_line_items pli
		JOIN purchase_orders po ON po.id = pli.po_id
		LEFT JOIN suppliers sup ON sup.id = po.supplier_id
		WHERE %s
		ORDER BY po.po_date DESC, pli.part_number ASC`, whereClause)

	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, models.MaterialTrackingSummary{}, fmt.Errorf("material tracking query: %w", err)
	}
	defer rows.Close()

	now := time.Now().UTC()
	var items []models.MaterialTrackingItem
	var summary models.MaterialTrackingSummary
	poMap := make(map[string]bool)

	for rows.Next() {
		var (
			pliID, poID, poNum, poDate, supID, supName, curr, partNum, desc, unit, expDate string
			uPrice, qty, lTotal, recQty, poTotal, advPaid                                  float64
		)
		if err := rows.Scan(
			&pliID, &poID, &poNum, &poDate, &supID, &supName, &curr,
			&partNum, &desc, &unit, &uPrice, &qty, &lTotal, &recQty,
			&expDate, &poTotal, &advPaid,
		); err != nil {
			return nil, summary, err
		}

		poMap[poID] = true
		summary.TotalItemsTracked++

		advPct := 0.0
		if poTotal > 0 {
			advPct = math.Min(100.0, (advPaid/poTotal)*100.0)
		}

		// Proportionate advance-paid quantity
		advPaidQty := math.Round((qty*(advPct/100.0))*100) / 100
		pendingQty := math.Max(0, qty-recQty)
		advPendingQty := math.Max(0, advPaidQty-recQty)
		advLockedCapital := math.Round((advPendingQty*uPrice)*100) / 100

		summary.TotalPendingQuantity += pendingQty
		summary.TotalAdvancePendingQuantity += advPendingQty
		summary.TotalAdvanceCapitalLocked += advLockedCapital

		fulfillment := "AWAITING_SHIPMENT"
		if recQty >= qty {
			fulfillment = "FULLY_RECEIVED"
		} else if recQty > 0 {
			fulfillment = "PARTIALLY_RECEIVED"
		} else if recQty > qty {
			fulfillment = "OVER_SUPPLIED"
		}

		daysDelayed := 0
		isDelayed := false
		if expDate != "" {
			if t, pErr := time.Parse("2006-01-02", expDate); pErr == nil {
				if now.After(t) && pendingQty > 0 {
					daysDelayed = int(now.Sub(t).Hours() / 24)
					isDelayed = true
					summary.DelayedItemsCount++
				}
			}
		}

		item := models.MaterialTrackingItem{
			POLineItemID:               pliID,
			POID:                       poID,
			PONumber:                   poNum,
			PODate:                     poDate,
			SupplierID:                 supID,
			SupplierName:               supName,
			Currency:                   curr,
			PartNumber:                 partNum,
			ItemDescription:            desc,
			Unit:                       unit,
			UnitPrice:                  uPrice,
			OrderedQuantity:            qty,
			OrderedAmount:              lTotal,
			AdvancePaidPercentage:      math.Round(advPct*10) / 10,
			AdvancePaidQuantity:        advPaidQty,
			ReceivedQuantity:           recQty,
			PendingQuantity:            pendingQty,
			AdvancePaidPendingQuantity: advPendingQty,
			AdvanceLockedCapital:       advLockedCapital,
			FulfillmentStatus:          fulfillment,
			ExpectedDeliveryDate:       expDate,
			DaysDelayed:                daysDelayed,
			IsDelayed:                  isDelayed,
		}

		items = append(items, item)
	}

	summary.TotalPOTracked = len(poMap)
	return items, summary, nil
}

// RecordMaterialReceipt logs inward material against a PO line item and increments received quantity.
func (r *PaymentPORepository) RecordMaterialReceipt(input models.MaterialReceiptInput) error {
	if strings.TrimSpace(input.POLineItemID) == "" {
		return errors.New("PO line item is required")
	}
	if input.QuantityReceived <= 0 {
		return errors.New("received quantity must be greater than zero")
	}
	if input.ReceiptDate == "" {
		input.ReceiptDate = time.Now().UTC().Format("2006-01-02")
	}

	receiptID := uuid.New().String()
	now := time.Now().UTC().Format(time.RFC3339)

	return transactions.WithinTx(context.Background(), r.db, func(tx *sql.Tx) error {
		_, err := tx.Exec(`
			INSERT INTO material_receipts (
				id, po_line_item_id, invoice_line_item_id, shipment_id,
				receipt_date, quantity_received, remarks, created_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			receiptID, input.POLineItemID, nullableString(input.InvoiceLineItemID),
			nullableString(input.ShipmentID), input.ReceiptDate, input.QuantityReceived,
			input.Remarks, now,
		)
		if err != nil {
			return fmt.Errorf("insert material receipt: %w", err)
		}

		_, err = tx.Exec(`
			UPDATE po_line_items
			SET received_quantity = received_quantity + ?
			WHERE id = ?`, input.QuantityReceived, input.POLineItemID)
		if err != nil {
			return fmt.Errorf("update po line item received quantity: %w", err)
		}

		return nil
	})
}

// GeneratePaymentAnnexure produces a structured formal Payment Annexure for banking or audit.
func (r *PaymentPORepository) GeneratePaymentAnnexure(paymentID, companyName string) (models.PaymentAnnexure, error) {
	payment, err := r.GetPaymentByID(paymentID)
	if err != nil {
		return models.PaymentAnnexure{}, err
	}

	var profileName, iecCode, gstin, pan, addr1, addr2, city, state, postal, country string
	var profileBank, profileAccount, profileIFSC, profileSWIFT, profileBranch, logoData string
	_ = r.db.QueryRow(`
		SELECT COALESCE(name, ''), COALESCE(iec_code, ''), COALESCE(gstin, ''), COALESCE(pan, ''),
		       COALESCE(address_line1, ''), COALESCE(address_line2, ''), COALESCE(city, ''),
		       COALESCE(state, ''), COALESCE(postal_code, ''), COALESCE(country, ''),
		       COALESCE(bank_name, ''), COALESCE(account_number, ''), COALESCE(ifsc_code, ''),
		       COALESCE(swift_code, ''), COALESCE(bank_branch, ''), COALESCE(logo_data, '')
		FROM company_profile LIMIT 1`).Scan(
		&profileName, &iecCode, &gstin, &pan, &addr1, &addr2, &city, &state, &postal, &country,
		&profileBank, &profileAccount, &profileIFSC, &profileSWIFT, &profileBranch, &logoData,
	)

	if strings.TrimSpace(profileName) != "" && (strings.TrimSpace(companyName) == "" || !strings.EqualFold(strings.TrimSpace(profileName), "Primary Company")) {
		companyName = profileName
	} else if strings.TrimSpace(companyName) == "" {
		companyName = "Primary Company"
	}

	var addrParts []string
	for _, p := range []string{addr1, addr2, city, state, postal, country} {
		if t := strings.TrimSpace(p); t != "" {
			addrParts = append(addrParts, t)
		}
	}
	remitterAddress := strings.Join(addrParts, ", ")

	remBank := strings.TrimSpace(payment.BankName)
	remAcct := strings.TrimSpace(payment.BankAccountNo)
	remIFSC := strings.TrimSpace(profileIFSC)
	remSWIFT := strings.TrimSpace(profileSWIFT)
	remBranch := strings.TrimSpace(profileBranch)
	remADCode := ""

	if strings.TrimSpace(payment.BankAccountID) != "" {
		var bName, bAcct, bBranch, bIFSC, bSWIFT, bADCode string
		if bErr := r.db.QueryRow(`
			SELECT COALESCE(bank_name, ''), COALESCE(account_number, ''), COALESCE(branch_name, ''),
			       COALESCE(ifsc_code, ''), COALESCE(swift_code, ''), COALESCE(ad_code, '')
			FROM company_bank_accounts WHERE id = ?`, strings.TrimSpace(payment.BankAccountID)).Scan(
			&bName, &bAcct, &bBranch, &bIFSC, &bSWIFT, &bADCode,
		); bErr == nil {
			if strings.TrimSpace(bName) != "" {
				remBank = strings.TrimSpace(bName)
			}
			if strings.TrimSpace(bAcct) != "" {
				remAcct = strings.TrimSpace(bAcct)
			}
			if strings.TrimSpace(bBranch) != "" {
				remBranch = strings.TrimSpace(bBranch)
			}
			if strings.TrimSpace(bIFSC) != "" {
				remIFSC = strings.TrimSpace(bIFSC)
			}
			if strings.TrimSpace(bSWIFT) != "" {
				remSWIFT = strings.TrimSpace(bSWIFT)
			}
			if strings.TrimSpace(bADCode) != "" {
				remADCode = strings.TrimSpace(bADCode)
			}
		}
	}
	if remBank == "" {
		remBank = strings.TrimSpace(profileBank)
	}
	if remAcct == "" {
		remAcct = strings.TrimSpace(profileAccount)
	}

	// Fetch supplier details
	var supAddr, supCountry string
	_ = r.db.QueryRow(`
		SELECT COALESCE(bank_address, ''), COALESCE(country, '')
		FROM suppliers WHERE id = ?`, payment.SupplierID).Scan(&supAddr, &supCountry)

	annexureNum := fmt.Sprintf("ANNX-%s", payment.VoucherNumber)
	now := time.Now().Format("2006-01-02")

	var annexureItems []models.PaymentAnnexureItem
	var totalGross, totalAdvAdj, totalDeduct, totalNet float64

	for idx, alloc := range payment.Allocations {
		docType := "Commercial Invoice"
		if payment.PaymentType == "ADVANCE_ADJUSTMENT" {
			docType = "Advance Adjustment"
		}
		docNum := alloc.InvoiceNumber
		docDate := payment.PaymentDate
		term := "Net Terms"
		var blNum, blDate, boeNum, boeDate, incoterm, linkedPO, dueDate string

		if strings.TrimSpace(alloc.InvoiceID) != "" {
			var invDate, poTermsDesc, shipIncoterm, poNum string
			var supDays int
			if qErr := r.db.QueryRow(`
				SELECT COALESCE(s.invoice_date, ''),
				       COALESCE(s.bl_awb_number, ''), COALESCE(s.bl_awb_date, ''),
				       COALESCE(bd.be_number, ''), COALESCE(bd.be_date, ''),
				       COALESCE(s.incoterm, ''), COALESCE(po.po_number, ''),
				       COALESCE(po.payment_terms_desc, ''), COALESCE(sup.default_payment_terms_days, 30)
				FROM invoices inv
				JOIN shipments s ON s.id = inv.shipment_id
				LEFT JOIN purchase_orders po ON po.id = COALESCE(NULLIF(inv.po_id, ''), NULLIF(s.po_id, ''))
				LEFT JOIN suppliers sup ON sup.id = s.supplier_id
				LEFT JOIN boe_details bd ON bd.id = s.boe_id
				WHERE inv.id = ?`, alloc.InvoiceID).Scan(
				&invDate, &blNum, &blDate, &boeNum, &boeDate, &shipIncoterm, &poNum, &poTermsDesc, &supDays,
			); qErr == nil {
				if strings.TrimSpace(invDate) != "" {
					docDate = invDate
				}
				incoterm = shipIncoterm
				linkedPO = poNum
				if supDays <= 0 {
					supDays = 30
				}
				term = fmt.Sprintf("Net %d Days", supDays)
				if strings.TrimSpace(poTermsDesc) != "" {
					term = poTermsDesc
				}
				if parsed, pErr := time.Parse("2006-01-02", docDate); pErr == nil {
					dueDate = parsed.AddDate(0, 0, supDays).Format("2006-01-02")
				}
			}
		} else if strings.TrimSpace(alloc.POID) != "" {
			docType = "PO Advance"
			docNum = alloc.PONumber
			term = alloc.MilestoneName
			var poDate, poIncoterm, poTermsDesc string
			if qErr := r.db.QueryRow(`
				SELECT COALESCE(po_date, ''), COALESCE(incoterm, ''), COALESCE(payment_terms_desc, '')
				FROM purchase_orders WHERE id = ?`, alloc.POID).Scan(&poDate, &poIncoterm, &poTermsDesc); qErr == nil {
				if strings.TrimSpace(poDate) != "" {
					docDate = poDate
				}
				incoterm = poIncoterm
				if strings.TrimSpace(term) == "" {
					term = poTermsDesc
				}
			}
			linkedPO = alloc.PONumber
		}

		item := models.PaymentAnnexureItem{
			SlNo:                 idx + 1,
			DocumentType:         docType,
			DocumentNumber:       docNum,
			DocumentDate:         docDate,
			BLAWBNumber:          blNum,
			BLAWBDate:            blDate,
			BOENumber:            boeNum,
			BOEDate:              boeDate,
			Incoterm:             incoterm,
			LinkedPONumber:       linkedPO,
			DueDate:              dueDate,
			GrossAmount:          alloc.GrossAmount,
			AdvanceAdjusted:      alloc.AdvanceAdjusted,
			Deductions:           alloc.Deductions,
			NetAmount:            alloc.NetPaidAmount,
			PaymentTermMilestone: term,
			Remarks:              alloc.Notes,
		}

		totalGross += alloc.GrossAmount
		totalAdvAdj += alloc.AdvanceAdjusted
		totalDeduct += alloc.Deductions
		totalNet += alloc.NetPaidAmount

		annexureItems = append(annexureItems, item)
	}

	prepBy := strings.TrimSpace(payment.PreparedBy)
	if prepBy == "" {
		prepBy = payment.CreatedBy
	}
	chkBy := strings.TrimSpace(payment.CheckedBy)
	if chkBy == "" {
		chkBy = "Finance Manager"
	}
	appBy := strings.TrimSpace(payment.ApprovedBy)
	if appBy == "" {
		appBy = "Authorized Signatory"
	}

	return models.PaymentAnnexure{
		AnnexureNumber:       annexureNum,
		PaymentVoucherNumber: payment.VoucherNumber,
		Status:               payment.Status,
		GeneratedDate:        now,
		PaymentDate:          payment.PaymentDate,
		ValueDate:            payment.ValueDate,
		PaymentMode:          payment.PaymentMode,
		RBIPurposeCode:       payment.RBIPurposeCode,
		BankChargesBearer:    payment.BankChargesBearer,
		BankChargesAmount:    payment.BankChargesAmount,
		RemitterCompany:      companyName,
		RemitterAddress:      remitterAddress,
		RemitterIEC:          iecCode,
		RemitterGSTIN:        gstin,
		RemitterPAN:          pan,
		RemitterBank:         remBank,
		RemitterAccount:      remAcct,
		RemitterIFSC:         remIFSC,
		RemitterSWIFT:        remSWIFT,
		RemitterBranch:       remBranch,
		RemitterADCode:       remADCode,
		RemitterLogoData:     logoData,
		ReferenceNumber:      payment.ReferenceNumber,
		SupplierID:           payment.SupplierID,
		SupplierName:         payment.SupplierName,
		SupplierAddress:      supAddr,
		SupplierCountry:      supCountry,
		BeneficiaryName:      payment.BeneficiaryName,
		BeneficiaryBank:      payment.BeneficiaryBank,
		BeneficiaryAccount:   payment.BeneficiaryAccount,
		BeneficiarySWIFT:     payment.BeneficiarySWIFT,
		BeneficiaryIBAN:      payment.BeneficiaryIBAN,
		Currency:             payment.Currency,
		ExchangeRate:         payment.ExchangeRate,
		INREquivalent:        payment.INREquivalent,
		Items:                annexureItems,
		TotalGrossAmount:     round2(totalGross),
		TotalAdvanceAdjusted: round2(totalAdvAdj),
		TotalDeductions:      round2(totalDeduct),
		TotalNetAmount:       round2(totalNet),
		NetAmountInWords:     formatAmountInWords(totalNet, payment.Currency),
		Notes:                payment.Notes,
		PreparedBy:           prepBy,
		CheckedBy:            chkBy,
		ApprovedBy:           appBy,
	}, nil
}

func nullableString(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}

// formatAmountInWords formats a currency amount into English words (Indian numbering for INR, zero-decimal for KRW/JPY).
func formatAmountInWords(amount float64, currency string) string {
	curr := normalizePaymentCurrency(currency)
	if curr == "" {
		curr = "USD"
	}

	if curr == "KRW" || curr == "JPY" {
		whole := int64(math.Round(amount))
		return fmt.Sprintf("%s %s Only", curr, numberToWords(whole))
	}

	totalCents := int64(math.Round(amount * 100))
	intPart := totalCents / 100
	decPart := totalCents % 100

	if curr == "INR" {
		res := fmt.Sprintf("INR %s", numberToIndianWords(intPart))
		if decPart > 0 {
			res += fmt.Sprintf(" and %d/100 Paise", decPart)
		}
		return res + " Only"
	}

	subUnit := "Cents"
	if curr == "GBP" {
		subUnit = "Pence"
	}
	res := fmt.Sprintf("%s %s", curr, numberToWords(intPart))
	if decPart > 0 {
		res += fmt.Sprintf(" and %d/100 %s", decPart, subUnit)
	}
	return res + " Only"
}

func numberToIndianWords(n int64) string {
	if n == 0 {
		return "Zero"
	}
	units := []string{"", "One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight", "Nine",
		"Ten", "Eleven", "Twelve", "Thirteen", "Fourteen", "Fifteen", "Sixteen", "Seventeen", "Eighteen", "Nineteen"}
	tens := []string{"", "", "Twenty", "Thirty", "Forty", "Fifty", "Sixty", "Seventy", "Eighty", "Ninety"}
	twoDigit := func(v int64) string {
		if v < 20 {
			return units[v]
		}
		out := tens[v/10]
		if v%10 > 0 {
			out += " " + units[v%10]
		}
		return out
	}

	var parts []string
	if crores := n / 10000000; crores > 0 {
		parts = append(parts, numberToIndianWords(crores)+" Crore")
		n %= 10000000
	}
	if lakhs := n / 100000; lakhs > 0 {
		parts = append(parts, twoDigit(lakhs)+" Lakh")
		n %= 100000
	}
	if thousands := n / 1000; thousands > 0 {
		parts = append(parts, twoDigit(thousands)+" Thousand")
		n %= 1000
	}
	if hundreds := n / 100; hundreds > 0 {
		parts = append(parts, units[hundreds]+" Hundred")
		n %= 100
	}
	if n > 0 {
		parts = append(parts, twoDigit(n))
	}
	return strings.Join(parts, " ")
}

func numberToWords(n int64) string {
	if n == 0 {
		return "Zero"
	}

	units := []string{"", "One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight", "Nine",
		"Ten", "Eleven", "Twelve", "Thirteen", "Fourteen", "Fifteen", "Sixteen", "Seventeen", "Eighteen", "Nineteen"}
	tens := []string{"", "", "Twenty", "Thirty", "Forty", "Fifty", "Sixty", "Seventy", "Eighty", "Ninety"}

	var convertChunk func(num int64) string
	convertChunk = func(num int64) string {
		var out string
		if num >= 100 {
			out += units[num/100] + " Hundred "
			num %= 100
		}
		if num >= 20 {
			out += tens[num/10] + " "
			num %= 10
		}
		if num > 0 {
			out += units[num] + " "
		}
		return strings.TrimSpace(out)
	}

	scales := []string{"", "Thousand", "Million", "Billion"}
	var parts []string
	scaleIdx := 0

	for n > 0 {
		chunk := n % 1000
		if chunk > 0 {
			chunkStr := convertChunk(chunk)
			if scales[scaleIdx] != "" {
				chunkStr += " " + scales[scaleIdx]
			}
			parts = append([]string{chunkStr}, parts...)
		}
		n /= 1000
		scaleIdx++
	}

	return strings.Join(parts, " ")
}

// ListCompanyBankAccounts returns configured corporate AD bank accounts.
func (r *PaymentPORepository) ListCompanyBankAccounts(includeInactive bool) ([]models.CompanyBankAccount, error) {
	where := "1=1"
	if !includeInactive {
		where = "is_active = 1"
	}
	rows, err := r.db.Query(fmt.Sprintf(`
		SELECT id, bank_name, account_number, branch_name, ifsc_code, swift_code, ad_code,
		       COALESCE(tally_ledger_name, ''), supported_currencies, is_default, is_active, COALESCE(notes, ''), created_at, updated_at
		FROM company_bank_accounts
		WHERE %s
		ORDER BY is_default DESC, bank_name ASC`, where))
	if err != nil {
		return nil, fmt.Errorf("list company bank accounts: %w", err)
	}
	defer rows.Close()

	var out []models.CompanyBankAccount
	for rows.Next() {
		var b models.CompanyBankAccount
		var isDef, isAct int
		if err := rows.Scan(
			&b.ID, &b.BankName, &b.AccountNumber, &b.BranchName, &b.IFSCCode, &b.SWIFTCode, &b.ADCode,
			&b.TallyLedgerName, &b.SupportedCurrencies, &isDef, &isAct, &b.Notes, &b.CreatedAt, &b.UpdatedAt,
		); err != nil {
			return nil, err
		}
		b.IsDefault = isDef == 1
		b.IsActive = isAct == 1
		out = append(out, b)
	}
	return out, nil
}


// SaveCompanyBankAccount creates or updates an AD bank account.
func (r *PaymentPORepository) SaveCompanyBankAccount(input models.CompanyBankAccountInput) (models.CompanyBankAccount, error) {
	bankName := strings.TrimSpace(input.BankName)
	if bankName == "" {
		return models.CompanyBankAccount{}, errors.New("bank name is required")
	}
	currencies := strings.TrimSpace(input.SupportedCurrencies)
	if currencies == "" {
		currencies = "USD,EUR,KRW,INR"
	}
	isActive := true
	if input.IsActive != nil {
		isActive = *input.IsActive
	}
	isDefault := input.IsDefault
	now := time.Now().UTC().Format(time.RFC3339)
	id := strings.TrimSpace(input.ID)

	err := transactions.WithinTx(context.Background(), r.db, func(tx *sql.Tx) error {
		var activeCount int
		_ = tx.QueryRow(`SELECT COUNT(*) FROM company_bank_accounts WHERE is_active = 1`).Scan(&activeCount)
		if activeCount == 0 && isActive {
			isDefault = true
		}
		if isDefault {
			if _, err := tx.Exec(`UPDATE company_bank_accounts SET is_default = 0`); err != nil {
				return err
			}
		}

		defInt := 0
		if isDefault {
			defInt = 1
		}
		actInt := 0
		if isActive {
			actInt = 1
		}

		if id == "" {
			id = uuid.New().String()
			_, err := tx.Exec(`
				INSERT INTO company_bank_accounts (
					id, bank_name, account_number, branch_name, ifsc_code, swift_code, ad_code,
					tally_ledger_name, supported_currencies, is_default, is_active, notes, created_at, updated_at
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				id, bankName, strings.TrimSpace(input.AccountNumber), strings.TrimSpace(input.BranchName),
				strings.TrimSpace(input.IFSCCode), strings.TrimSpace(input.SWIFTCode), strings.TrimSpace(input.ADCode),
				strings.TrimSpace(input.TallyLedgerName), currencies, defInt, actInt, strings.TrimSpace(input.Notes), now, now,
			)
			return err
		}

		res, err := tx.Exec(`
			UPDATE company_bank_accounts
			SET bank_name = ?, account_number = ?, branch_name = ?, ifsc_code = ?, swift_code = ?,
			    ad_code = ?, tally_ledger_name = ?, supported_currencies = ?, is_default = ?, is_active = ?, notes = ?, updated_at = ?
			WHERE id = ?`,
			bankName, strings.TrimSpace(input.AccountNumber), strings.TrimSpace(input.BranchName),
			strings.TrimSpace(input.IFSCCode), strings.TrimSpace(input.SWIFTCode), strings.TrimSpace(input.ADCode),
			strings.TrimSpace(input.TallyLedgerName), currencies, defInt, actInt, strings.TrimSpace(input.Notes), now, id,
		)
		if err != nil {
			return err
		}
		aff, _ := res.RowsAffected()
		if aff == 0 {
			return fmt.Errorf("bank account %q not found", id)
		}
		return nil
	})
	if err != nil {
		return models.CompanyBankAccount{}, fmt.Errorf("save company bank account: %w", err)
	}

	var b models.CompanyBankAccount
	var isDef, isAct int
	if err := r.db.QueryRow(`
		SELECT id, bank_name, account_number, branch_name, ifsc_code, swift_code, ad_code,
		       COALESCE(tally_ledger_name, ''), supported_currencies, is_default, is_active, COALESCE(notes, ''), created_at, updated_at
		FROM company_bank_accounts WHERE id = ?`, id).Scan(
		&b.ID, &b.BankName, &b.AccountNumber, &b.BranchName, &b.IFSCCode, &b.SWIFTCode, &b.ADCode,
		&b.TallyLedgerName, &b.SupportedCurrencies, &isDef, &isAct, &b.Notes, &b.CreatedAt, &b.UpdatedAt,
	); err != nil {
		return models.CompanyBankAccount{}, err
	}
	b.IsDefault = isDef == 1
	b.IsActive = isAct == 1
	return b, nil
}

// DeleteCompanyBankAccount hard-deletes unused accounts or soft-deactivates accounts referenced by payments.
func (r *PaymentPORepository) DeleteCompanyBankAccount(id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("bank account id is required")
	}
	var refCount int
	if err := r.db.QueryRow(`SELECT COUNT(*) FROM payments WHERE bank_account_id = ? AND deleted_at IS NULL`, id).Scan(&refCount); err != nil {
		return err
	}
	if refCount > 0 {
		now := time.Now().UTC().Format(time.RFC3339)
		_, err := r.db.Exec(`UPDATE company_bank_accounts SET is_active = 0, is_default = 0, updated_at = ? WHERE id = ?`, now, id)
		return err
	}
	res, err := r.db.Exec(`DELETE FROM company_bank_accounts WHERE id = ?`, id)
	if err != nil {
		return err
	}
	aff, _ := res.RowsAffected()
	if aff == 0 {
		return fmt.Errorf("bank account %q not found", id)
	}
	return nil
}

// CheckPOSameBankWarning checks if remitting via the selected AD bank differs from the AD bank used on prior PO advances.
func (r *PaymentPORepository) CheckPOSameBankWarning(poIDs []string, bankAccountID, bankName string) ([]models.BankMismatchWarning, error) {
	selID := strings.TrimSpace(bankAccountID)
	selName := strings.TrimSpace(bankName)
	if selID != "" {
		var dbName string
		if err := r.db.QueryRow(`SELECT COALESCE(bank_name, '') FROM company_bank_accounts WHERE id = ?`, selID).Scan(&dbName); err == nil && strings.TrimSpace(dbName) != "" {
			selName = strings.TrimSpace(dbName)
		}
	}
	if selID == "" && selName == "" {
		return nil, nil
	}

	seenPO := make(map[string]bool)
	var warnings []models.BankMismatchWarning

	for _, rawPOID := range poIDs {
		poID := strings.TrimSpace(rawPOID)
		if poID == "" || seenPO[poID] {
			continue
		}
		seenPO[poID] = true

		rows, err := r.db.Query(`
			SELECT DISTINCT COALESCE(po.po_number, ''), COALESCE(p.bank_account_id, ''), COALESCE(p.bank_name, '')
			FROM payment_allocations pa
			JOIN payments p ON p.id = pa.payment_id
			JOIN purchase_orders po ON po.id = pa.po_id
			WHERE pa.po_id = ?
			  AND (pa.invoice_id IS NULL OR pa.invoice_id = '')
			  AND p.deleted_at IS NULL
			  AND p.status IN ('DRAFT', 'PROCESSED')
			  AND (COALESCE(p.bank_account_id, '') != '' OR COALESCE(TRIM(p.bank_name), '') != '')`, poID)
		if err != nil {
			return nil, fmt.Errorf("check same bank warning: %w", err)
		}

		for rows.Next() {
			var poNum, advBankID, advBankName string
			if err := rows.Scan(&poNum, &advBankID, &advBankName); err != nil {
				rows.Close()
				return nil, err
			}
			advBankID = strings.TrimSpace(advBankID)
			advBankName = strings.TrimSpace(advBankName)

			mismatch := false
			if selID != "" && advBankID != "" {
				mismatch = selID != advBankID
			} else if advBankName != "" && selName != "" {
				mismatch = !strings.EqualFold(advBankName, selName)
			}

			if mismatch {
				dispAdv := advBankName
				if dispAdv == "" {
					dispAdv = advBankID
				}
				dispSel := selName
				if dispSel == "" {
					dispSel = selID
				}
				warnings = append(warnings, models.BankMismatchWarning{
					POID:                  poID,
					PONumber:              poNum,
					AdvanceBankAccountID:  advBankID,
					AdvanceBankName:       dispAdv,
					SelectedBankAccountID: selID,
					SelectedBankName:      dispSel,
					Message: fmt.Sprintf(
						"PO %s advance was remitted via %s, while this payment uses %s. Under FEMA rules, notify both AD banks before switching.",
						poNum, dispAdv, dispSel,
					),
				})
				break
			}
		}
		rows.Close()
	}

	return warnings, nil
}

// ConfirmPayment promotes a DRAFT voucher to PROCESSED with mandatory bank UTR and bank FX rate (for non-INR).
func (r *PaymentPORepository) ConfirmPayment(input models.ConfirmPaymentInput, approver string) (models.Payment, error) {
	payID := strings.TrimSpace(input.PaymentID)
	if payID == "" {
		return models.Payment{}, errors.New("paymentId is required")
	}
	now := time.Now().UTC().Format(time.RFC3339)

	err := transactions.WithinTx(context.Background(), r.db, func(tx *sql.Tx) error {
		var status, payType, currency, payDate, bankAcctID, bankName, bankAccNo, bearer, purpose, notes string
		var totalAmt, chargesAmt float64
		err := tx.QueryRow(`
			SELECT status, payment_type, currency, payment_date, total_amount,
			       COALESCE(bank_account_id, ''), bank_name, bank_account_no,
			       COALESCE(bank_charges_bearer, 'OUR'), COALESCE(bank_charges_amount, 0.0),
			       COALESCE(rbi_purpose_code, ''), COALESCE(notes, '')
			FROM payments
			WHERE id = ? AND deleted_at IS NULL`, payID).Scan(
			&status, &payType, &currency, &payDate, &totalAmt,
			&bankAcctID, &bankName, &bankAccNo, &bearer, &chargesAmt, &purpose, &notes,
		)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("payment %q not found", payID)
			}
			return err
		}
		if status != "DRAFT" {
			return fmt.Errorf("only DRAFT payments can be confirmed (current status: %s)", status)
		}

		ref := strings.TrimSpace(input.ReferenceNumber)
		if payType != "ADVANCE_ADJUSTMENT" && ref == "" {
			return errors.New("bank UTR / reference number is required to confirm payment")
		}

		normCurr := normalizePaymentCurrency(currency)
		fx := input.ExchangeRate
		if normCurr == "INR" {
			fx = 1.0
		} else if fx <= 0 || fx == 1.0 {
			return fmt.Errorf("actual bank exchange rate (> 0, not 1.0) is required to confirm %s payment", normCurr)
		}
		inrEq := round2(totalAmt * fx)

		if strings.TrimSpace(input.PaymentDate) != "" {
			payDate = strings.TrimSpace(input.PaymentDate)
		}
		if strings.TrimSpace(input.BankAccountID) != "" {
			bankAcctID = strings.TrimSpace(input.BankAccountID)
			var bName, bAcc string
			if bErr := tx.QueryRow(`SELECT COALESCE(bank_name, ''), COALESCE(account_number, '') FROM company_bank_accounts WHERE id = ?`, bankAcctID).Scan(&bName, &bAcc); bErr == nil {
				if strings.TrimSpace(bName) != "" {
					bankName = bName
				}
				if strings.TrimSpace(bAcc) != "" {
					bankAccNo = bAcc
				}
			}
		}
		if strings.TrimSpace(input.BankName) != "" {
			bankName = strings.TrimSpace(input.BankName)
		}
		if strings.TrimSpace(input.BankAccountNo) != "" {
			bankAccNo = strings.TrimSpace(input.BankAccountNo)
		}
		if strings.TrimSpace(input.BankChargesBearer) != "" {
			bearer = strings.ToUpper(strings.TrimSpace(input.BankChargesBearer))
			if bearer != "OUR" && bearer != "SHA" && bearer != "BEN" {
				return fmt.Errorf("invalid bank charges bearer %q", bearer)
			}
		}
		if input.BankChargesAmount > 0 {
			chargesAmt = round2(input.BankChargesAmount)
		}
		if strings.TrimSpace(input.RBIPurposeCode) != "" {
			purpose = strings.TrimSpace(input.RBIPurposeCode)
		}
		if strings.TrimSpace(input.Notes) != "" {
			notes = strings.TrimSpace(input.Notes)
		}

		_, err = tx.Exec(`
			UPDATE payments
			SET status = 'PROCESSED',
			    payment_date = ?,
			    value_date = COALESCE(NULLIF(?, ''), value_date),
			    reference_number = ?,
			    exchange_rate = ?,
			    inr_equivalent = ?,
			    bank_account_id = ?,
			    bank_name = ?,
			    bank_account_no = ?,
			    bank_charges_bearer = ?,
			    bank_charges_amount = ?,
			    rbi_purpose_code = ?,
			    notes = ?,
			    approved_by = ?,
			    updated_at = ?
			WHERE id = ?`,
			payDate, strings.TrimSpace(input.ValueDate), ref, fx, inrEq,
			nullableString(bankAcctID), bankName, bankAccNo,
			bearer, chargesAmt, purpose, notes, approver, now, payID,
		)
		if err != nil {
			return fmt.Errorf("confirm payment: %w", err)
		}

		poRows, pErr := tx.Query(`
			SELECT DISTINCT COALESCE(NULLIF(pa.po_id, ''), NULLIF(inv.po_id, ''), NULLIF(s.po_id, ''), '')
			FROM payment_allocations pa
			LEFT JOIN invoices inv ON inv.id = pa.invoice_id
			LEFT JOIN shipments s ON s.id = inv.shipment_id
			WHERE pa.payment_id = ?`, payID)
		if pErr == nil {
			var poIDs []string
			for poRows.Next() {
				var pid string
				if sErr := poRows.Scan(&pid); sErr == nil && pid != "" {
					poIDs = append(poIDs, pid)
				}
			}
			poRows.Close()
			for _, pid := range poIDs {
				if sErr := r.syncPOMilestonesAndStatus(tx, pid, now); sErr != nil {
					return sErr
				}
			}
		}
		return nil
	})
	if err != nil {
		return models.Payment{}, err
	}

	return r.GetPaymentByID(payID)
}

// CancelPayment cancels a DRAFT or PROCESSED voucher and syncs affected POs/milestones.
func (r *PaymentPORepository) CancelPayment(id, reason, actor string) (models.Payment, error) {
	payID := strings.TrimSpace(id)
	reason = strings.TrimSpace(reason)
	if payID == "" {
		return models.Payment{}, errors.New("payment id is required")
	}
	if reason == "" {
		return models.Payment{}, errors.New("cancellation reason is required")
	}
	now := time.Now().UTC().Format(time.RFC3339)

	err := transactions.WithinTx(context.Background(), r.db, func(tx *sql.Tx) error {
		var status string
		err := tx.QueryRow(`SELECT status FROM payments WHERE id = ? AND deleted_at IS NULL`, payID).Scan(&status)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("payment %q not found", payID)
			}
			return err
		}
		if status == "CANCELLED" {
			return errors.New("payment is already cancelled")
		}

		poRows, pErr := tx.Query(`
			SELECT DISTINCT COALESCE(NULLIF(pa.po_id, ''), NULLIF(inv.po_id, ''), NULLIF(s.po_id, ''), '')
			FROM payment_allocations pa
			LEFT JOIN invoices inv ON inv.id = pa.invoice_id
			LEFT JOIN shipments s ON s.id = inv.shipment_id
			WHERE pa.payment_id = ?`, payID)
		var affectedPOs []string
		if pErr == nil {
			for poRows.Next() {
				var pid string
				if sErr := poRows.Scan(&pid); sErr == nil && pid != "" {
					affectedPOs = append(affectedPOs, pid)
				}
			}
			poRows.Close()
		}

		if _, err := tx.Exec(`
			UPDATE payments
			SET status = 'CANCELLED',
			    cancelled_at = ?,
			    cancelled_by = ?,
			    cancel_reason = ?,
			    updated_at = ?
			WHERE id = ?`, now, actor, reason, now, payID); err != nil {
			return fmt.Errorf("cancel payment: %w", err)
		}

		for _, pid := range affectedPOs {
			if err := r.syncPOMilestonesAndStatus(tx, pid, now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return models.Payment{}, err
	}

	return r.GetPaymentByID(payID)
}

// UpdatePayment updates a DRAFT payment (header and optional allocations) or PROCESSED payment (metadata only).
func (r *PaymentPORepository) UpdatePayment(input models.UpdatePaymentInput, actor string, isApprover bool) (models.Payment, error) {
	payID := strings.TrimSpace(input.PaymentID)
	if payID == "" {
		return models.Payment{}, errors.New("paymentId is required")
	}
	now := time.Now().UTC().Format(time.RFC3339)

	err := transactions.WithinTx(context.Background(), r.db, func(tx *sql.Tx) error {
		var status, payType, currency, payDate, payMode, bankAcctID, bankName, bankAccNo, refNo, valDate, purpose, bearer, benName, benBank, benAcct, benSwift, benIBAN, notes string
		var fx, totalAmt, chargesAmt float64
		err := tx.QueryRow(`
			SELECT status, payment_type, currency, payment_date, payment_mode, exchange_rate, total_amount,
			       COALESCE(bank_account_id, ''), bank_name, bank_account_no, reference_number, COALESCE(value_date, ''),
			       COALESCE(rbi_purpose_code, ''), COALESCE(bank_charges_bearer, 'OUR'), COALESCE(bank_charges_amount, 0.0),
			       beneficiary_name, beneficiary_bank, beneficiary_account, beneficiary_swift, beneficiary_iban, COALESCE(notes, '')
			FROM payments
			WHERE id = ? AND deleted_at IS NULL`, payID).Scan(
			&status, &payType, &currency, &payDate, &payMode, &fx, &totalAmt,
			&bankAcctID, &bankName, &bankAccNo, &refNo, &valDate,
			&purpose, &bearer, &chargesAmt,
			&benName, &benBank, &benAcct, &benSwift, &benIBAN, &notes,
		)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("payment %q not found", payID)
			}
			return err
		}
		if status == "CANCELLED" {
			return errors.New("cannot update a cancelled payment")
		}
		if status == "PROCESSED" {
			if !isApprover {
				return errors.New("approval permission required to edit a processed payment")
			}
			if len(input.Allocations) > 0 {
				return errors.New("cannot modify allocations on a processed payment; cancel and create a new payment instead")
			}
		}

		if strings.TrimSpace(input.BankAccountID) != "" {
			bankAcctID = strings.TrimSpace(input.BankAccountID)
			var bName, bAcc string
			if bErr := tx.QueryRow(`SELECT COALESCE(bank_name, ''), COALESCE(account_number, '') FROM company_bank_accounts WHERE id = ?`, bankAcctID).Scan(&bName, &bAcc); bErr == nil {
				if strings.TrimSpace(bName) != "" {
					bankName = bName
				}
				if strings.TrimSpace(bAcc) != "" {
					bankAccNo = bAcc
				}
			}
		}
		if strings.TrimSpace(input.BankName) != "" {
			bankName = strings.TrimSpace(input.BankName)
		}
		if strings.TrimSpace(input.BankAccountNo) != "" {
			bankAccNo = strings.TrimSpace(input.BankAccountNo)
		}
		if strings.TrimSpace(input.ReferenceNumber) != "" {
			refNo = strings.TrimSpace(input.ReferenceNumber)
		}
		if strings.TrimSpace(input.ValueDate) != "" {
			valDate = strings.TrimSpace(input.ValueDate)
		}
		if strings.TrimSpace(input.RBIPurposeCode) != "" {
			purpose = strings.TrimSpace(input.RBIPurposeCode)
		}
		if strings.TrimSpace(input.BankChargesBearer) != "" {
			bearer = strings.ToUpper(strings.TrimSpace(input.BankChargesBearer))
		}
		if input.BankChargesAmount > 0 {
			chargesAmt = round2(input.BankChargesAmount)
		}
		if input.Notes != "" {
			notes = input.Notes
		}

		normCurr := normalizePaymentCurrency(currency)
		if input.ExchangeRate > 0 {
			if status == "PROCESSED" && normCurr != "INR" && input.ExchangeRate == 1.0 {
				return fmt.Errorf("processed %s payment requires actual bank exchange rate (not 1.0)", normCurr)
			}
			fx = input.ExchangeRate
		}
		if normCurr == "INR" {
			fx = 1.0
		}

		if status == "DRAFT" {
			if strings.TrimSpace(input.PaymentDate) != "" {
				payDate = strings.TrimSpace(input.PaymentDate)
			}
			if strings.TrimSpace(input.PaymentMode) != "" {
				payMode = strings.ToUpper(strings.TrimSpace(input.PaymentMode))
			}
			if strings.TrimSpace(input.BeneficiaryName) != "" {
				benName = strings.TrimSpace(input.BeneficiaryName)
			}
			if strings.TrimSpace(input.BeneficiaryBank) != "" {
				benBank = strings.TrimSpace(input.BeneficiaryBank)
			}
			if strings.TrimSpace(input.BeneficiaryAccount) != "" {
				benAcct = strings.TrimSpace(input.BeneficiaryAccount)
			}
			if strings.TrimSpace(input.BeneficiarySWIFT) != "" {
				benSwift = strings.TrimSpace(input.BeneficiarySWIFT)
			}
			if strings.TrimSpace(input.BeneficiaryIBAN) != "" {
				benIBAN = strings.TrimSpace(input.BeneficiaryIBAN)
			}
			if input.TotalAmount > 0 {
				totalAmt = round2(input.TotalAmount)
			}
		}

		var inrEq sql.NullFloat64
		if normCurr == "INR" {
			inrEq = sql.NullFloat64{Float64: round2(totalAmt), Valid: true}
		} else if fx > 0 && fx != 1.0 {
			inrEq = sql.NullFloat64{Float64: round2(totalAmt * fx), Valid: true}
		}

		_, err = tx.Exec(`
			UPDATE payments
			SET payment_date = ?, payment_mode = ?, exchange_rate = ?, inr_equivalent = ?, total_amount = ?,
			    bank_account_id = ?, bank_name = ?, bank_account_no = ?, reference_number = ?, value_date = ?,
			    rbi_purpose_code = ?, bank_charges_bearer = ?, bank_charges_amount = ?,
			    beneficiary_name = ?, beneficiary_bank = ?, beneficiary_account = ?, beneficiary_swift = ?, beneficiary_iban = ?,
			    notes = ?, updated_at = ?
			WHERE id = ?`,
			payDate, payMode, fx, inrEq, totalAmt,
			nullableString(bankAcctID), bankName, bankAccNo, refNo, nullableString(valDate),
			purpose, bearer, chargesAmt,
			benName, benBank, benAcct, benSwift, benIBAN,
			notes, now, payID,
		)
		return err
	})
	if err != nil {
		return models.Payment{}, err
	}

	return r.GetPaymentByID(payID)
}

// GetPaymentSummary returns server-computed KPI counts and currency-grouped totals for all matching vouchers.
func (r *PaymentPORepository) GetPaymentSummary(req models.PaymentPageRequest) (models.PaymentSummary, error) {
	whereClause, args := buildPaymentsWhereClause(req)

	var out models.PaymentSummary
	summaryQuery := fmt.Sprintf(`
		SELECT COUNT(*),
		       COALESCE(SUM(CASE WHEN p.status = 'DRAFT' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN p.status = 'PROCESSED' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN p.status = 'CANCELLED' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN p.status != 'CANCELLED' AND p.payment_type = 'PO_ADVANCE' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN p.status != 'CANCELLED' AND p.payment_type = 'SINGLE_INVOICE' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN p.status != 'CANCELLED' AND p.payment_type = 'MULTI_INVOICE_BATCH' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN p.status != 'CANCELLED' AND p.payment_type = 'ADVANCE_ADJUSTMENT' THEN 1 ELSE 0 END), 0),
		       COALESCE(ROUND(SUM(CASE WHEN p.status != 'CANCELLED' AND p.inr_equivalent IS NOT NULL THEN p.inr_equivalent ELSE 0 END), 2), 0.0),
		       COALESCE(SUM(CASE WHEN p.status != 'CANCELLED' AND UPPER(TRIM(p.currency)) != 'INR' AND p.inr_equivalent IS NULL THEN 1 ELSE 0 END), 0)
		FROM payments p
		LEFT JOIN suppliers sup ON sup.id = p.supplier_id
		WHERE %s`, whereClause)

	if err := r.db.QueryRow(summaryQuery, args...).Scan(
		&out.TotalVouchers, &out.DraftCount, &out.ProcessedCount, &out.CancelledCount,
		&out.POAdvanceCount, &out.SingleInvoiceCount, &out.MultiBatchCount, &out.AdvanceAdjCount,
		&out.TotalINREquivalent, &out.UnratedNonINRCount,
	); err != nil {
		return models.PaymentSummary{}, fmt.Errorf("payment summary query: %w", err)
	}

	currQuery := fmt.Sprintf(`
		SELECT CASE WHEN UPPER(TRIM(p.currency)) = 'EURO' THEN 'EUR' ELSE UPPER(TRIM(p.currency)) END AS norm_curr,
		       COUNT(*),
		       ROUND(SUM(p.total_amount), 2),
		       ROUND(SUM(CASE WHEN p.inr_equivalent IS NOT NULL THEN p.inr_equivalent ELSE 0 END), 2),
		       COALESCE(SUM(CASE WHEN UPPER(TRIM(p.currency)) != 'INR' AND p.inr_equivalent IS NULL THEN 1 ELSE 0 END), 0)
		FROM payments p
		LEFT JOIN suppliers sup ON sup.id = p.supplier_id
		WHERE %s AND p.status != 'CANCELLED'
		GROUP BY norm_curr
		ORDER BY CASE norm_curr WHEN 'KRW' THEN 0 WHEN 'USD' THEN 1 WHEN 'EUR' THEN 2 WHEN 'INR' THEN 3 ELSE 4 END, norm_curr ASC`,
		whereClause)

	rows, err := r.db.Query(currQuery, args...)
	if err != nil {
		return models.PaymentSummary{}, fmt.Errorf("payment currency summary query: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var ct models.PaymentCurrencyTotal
		if err := rows.Scan(&ct.Currency, &ct.Count, &ct.TotalAmount, &ct.RatedINREquivalent, &ct.UnratedCount); err != nil {
			return models.PaymentSummary{}, err
		}
		out.ByCurrency = append(out.ByCurrency, ct)
	}

	return out, nil
}

func currencyOrderRank(raw string) int {
	switch normalizePaymentCurrency(raw) {
	case "KRW":
		return 0
	case "USD":
		return 1
	case "EUR":
		return 2
	case "INR":
		return 3
	default:
		return 4
	}
}

func (r *PaymentPORepository) nextApprovalBatchNumber(tx *sql.Tx, refDateStr string) (string, error) {
	fyFrom := "04-01"
	_ = tx.QueryRow(`SELECT COALESCE(NULLIF(TRIM(financial_year_from), ''), '04-01') FROM company_profile LIMIT 1`).Scan(&fyFrom)
	startMonth := 4
	if parts := strings.Split(fyFrom, "-"); len(parts) >= 1 {
		var m int
		if _, err := fmt.Sscanf(parts[0], "%d", &m); err == nil && m >= 1 && m <= 12 {
			startMonth = m
		}
	}

	refDate := time.Now().UTC()
	if strings.TrimSpace(refDateStr) != "" {
		if parsed, err := time.Parse("2006-01-02", strings.TrimSpace(refDateStr)); err == nil {
			refDate = parsed
		}
	}

	fyStartYear := refDate.Year()
	if int(refDate.Month()) < startMonth {
		fyStartYear--
	}
	fyKey := fmt.Sprintf("%02d-%02d", fyStartYear%100, (fyStartYear+1)%100)
	counterKey := "MAB:" + fyKey

	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := tx.Exec(`
		INSERT INTO payment_voucher_counters (fy_key, last_seq, updated_at)
		VALUES (?, 1, ?)
		ON CONFLICT(fy_key) DO UPDATE SET
			last_seq = payment_voucher_counters.last_seq + 1,
			updated_at = excluded.updated_at`, counterKey, now); err != nil {
		return "", fmt.Errorf("increment approval batch counter: %w", err)
	}
	var seq int
	if err := tx.QueryRow(`SELECT last_seq FROM payment_voucher_counters WHERE fy_key = ?`, counterKey).Scan(&seq); err != nil {
		return "", fmt.Errorf("read approval batch sequence: %w", err)
	}
	return fmt.Sprintf("MAB/%s/%04d", fyKey, seq), nil
}

// CreateApprovalBatch creates one consolidated Monthly Approval Batch and one DRAFT voucher per (Supplier, Currency).
func (r *PaymentPORepository) CreateApprovalBatch(input models.CreateApprovalBatchInput, user string) (models.ApprovalBatch, error) {
	if len(input.ShipmentIDs) == 0 && len(input.InvoiceIDs) == 0 {
		return models.ApprovalBatch{}, errors.New("at least one shipmentId or invoiceId is required")
	}

	payDate := strings.TrimSpace(input.PaymentDate)
	if payDate == "" {
		payDate = time.Now().UTC().Format("2006-01-02")
	}
	payMode := strings.ToUpper(strings.TrimSpace(input.PaymentMode))
	if payMode == "" {
		payMode = "WIRE_TRANSFER"
	}

	bankAccountID := strings.TrimSpace(input.BankAccountID)
	bankName := strings.TrimSpace(input.BankName)
	bankAccountNo := strings.TrimSpace(input.BankAccountNo)
	if bankAccountID != "" {
		var bName, bAcc string
		if bErr := r.db.QueryRow(`SELECT COALESCE(bank_name, ''), COALESCE(account_number, '') FROM company_bank_accounts WHERE id = ?`, bankAccountID).Scan(&bName, &bAcc); bErr == nil {
			if strings.TrimSpace(bName) != "" {
				bankName = strings.TrimSpace(bName)
			}
			if strings.TrimSpace(bAcc) != "" {
				bankAccountNo = strings.TrimSpace(bAcc)
			}
		}
	}

	type batchCandidate struct {
		invoiceID     string
		shipmentID    string
		supplierID    string
		supplierName  string
		invoiceNumber string
		invoiceDate   string
		currency      string
		pending       float64
		linkedPOID    string
	}

	seenInv := make(map[string]bool)
	seenShip := make(map[string]bool)
	var payable []batchCandidate
	var skipped []models.ApprovalBatchSkippedItem

	resolveAndCheck := func(query string, arg string, missingShipID string) error {
		var invID, shipID, supID, supName, invNum, invDate, invCurr, linkedPOID string
		var grossAmt float64
		err := r.db.QueryRow(query, arg).Scan(
			&invID, &shipID, &supID, &supName, &invNum, &invDate, &invCurr, &grossAmt, &linkedPOID,
		)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				if missingShipID != "" {
					var sSup, sInv string
					_ = r.db.QueryRow(`SELECT COALESCE(sup.supplier_name, ''), COALESCE(s.invoice_number, '') FROM shipments s LEFT JOIN suppliers sup ON sup.id = s.supplier_id WHERE s.id = ?`, missingShipID).Scan(&sSup, &sInv)
					skipped = append(skipped, models.ApprovalBatchSkippedItem{
						ShipmentID:    missingShipID,
						InvoiceNumber: sInv,
						SupplierName:  sSup,
						Reason:        "No invoice record found for shipment",
					})
				}
				return nil
			}
			return err
		}
		if seenInv[invID] {
			return nil
		}
		seenInv[invID] = true

		var settled float64
		_ = r.db.QueryRow(`
			SELECT COALESCE(SUM(pa.gross_amount), 0.0)
			FROM payment_allocations pa
			JOIN payments p ON p.id = pa.payment_id
			WHERE pa.invoice_id = ?
			  AND p.deleted_at IS NULL
			  AND p.status IN ('DRAFT', 'PROCESSED')`, invID).Scan(&settled)

		pending := round2(grossAmt - settled)
		if pending <= 0.01 {
			skipped = append(skipped, models.ApprovalBatchSkippedItem{
				ShipmentID:    shipID,
				InvoiceID:     invID,
				InvoiceNumber: invNum,
				SupplierName:  supName,
				Reason:        "Already paid or reserved in an existing draft voucher",
			})
			return nil
		}

		payable = append(payable, batchCandidate{
			invoiceID:     invID,
			shipmentID:    shipID,
			supplierID:    supID,
			supplierName:  supName,
			invoiceNumber: invNum,
			invoiceDate:   invDate,
			currency:      normalizePaymentCurrency(invCurr),
			pending:       pending,
			linkedPOID:    linkedPOID,
		})
		return nil
	}

	const byInvoiceSQL = `
		SELECT inv.id, s.id, s.supplier_id, COALESCE(sup.supplier_name, ''),
		       s.invoice_number, s.invoice_date, s.invoice_currency,
		       COALESCE((
		           SELECT SUM(ROUND(ili.quantity * ili.unit_price, inv.line_total_decimals))
		           FROM invoice_line_items ili
		           WHERE ili.invoice_id = inv.id AND ili.deleted_at IS NULL
		       ), s.invoice_value),
		       COALESCE(NULLIF(inv.po_id, ''), NULLIF(s.po_id, ''), '')
		FROM invoices inv
		JOIN shipments s ON s.id = inv.shipment_id
		LEFT JOIN suppliers sup ON sup.id = s.supplier_id
		WHERE inv.id = ? AND inv.deleted_at IS NULL AND s.deleted_at IS NULL`

	const byShipmentSQL = `
		SELECT inv.id, s.id, s.supplier_id, COALESCE(sup.supplier_name, ''),
		       s.invoice_number, s.invoice_date, s.invoice_currency,
		       COALESCE((
		           SELECT SUM(ROUND(ili.quantity * ili.unit_price, inv.line_total_decimals))
		           FROM invoice_line_items ili
		           WHERE ili.invoice_id = inv.id AND ili.deleted_at IS NULL
		       ), s.invoice_value),
		       COALESCE(NULLIF(inv.po_id, ''), NULLIF(s.po_id, ''), '')
		FROM invoices inv
		JOIN shipments s ON s.id = inv.shipment_id
		LEFT JOIN suppliers sup ON sup.id = s.supplier_id
		WHERE inv.shipment_id = ? AND inv.deleted_at IS NULL AND s.deleted_at IS NULL
		ORDER BY inv.id ASC LIMIT 1`

	for _, rawInv := range input.InvoiceIDs {
		invID := strings.TrimSpace(rawInv)
		if invID == "" {
			continue
		}
		if err := resolveAndCheck(byInvoiceSQL, invID, ""); err != nil {
			return models.ApprovalBatch{}, fmt.Errorf("resolve invoice %q: %w", invID, err)
		}
	}
	for _, rawShip := range input.ShipmentIDs {
		shipID := strings.TrimSpace(rawShip)
		if shipID == "" || seenShip[shipID] {
			continue
		}
		seenShip[shipID] = true
		if err := resolveAndCheck(byShipmentSQL, shipID, shipID); err != nil {
			return models.ApprovalBatch{}, fmt.Errorf("resolve shipment %q: %w", shipID, err)
		}
	}

	if len(payable) == 0 {
		return models.ApprovalBatch{}, errors.New("no unpaid invoices available to create approval batch")
	}

	type groupKey struct {
		supplierID string
		currency   string
	}
	type voucherGroup struct {
		key          groupKey
		supplierName string
		items        []batchCandidate
		total        float64
	}
	groupMap := make(map[groupKey]*voucherGroup)
	for _, c := range payable {
		k := groupKey{supplierID: c.supplierID, currency: c.currency}
		g, ok := groupMap[k]
		if !ok {
			g = &voucherGroup{key: k, supplierName: c.supplierName}
			groupMap[k] = g
		}
		g.items = append(g.items, c)
		g.total = round2(g.total + c.pending)
	}

	groups := make([]*voucherGroup, 0, len(groupMap))
	for _, g := range groupMap {
		sort.Slice(g.items, func(i, j int) bool {
			if g.items[i].invoiceDate != g.items[j].invoiceDate {
				return g.items[i].invoiceDate < g.items[j].invoiceDate
			}
			return g.items[i].invoiceNumber < g.items[j].invoiceNumber
		})
		groups = append(groups, g)
	}
	sort.Slice(groups, func(i, j int) bool {
		ri := currencyOrderRank(groups[i].key.currency)
		rj := currencyOrderRank(groups[j].key.currency)
		if ri != rj {
			return ri < rj
		}
		if groups[i].key.currency != groups[j].key.currency {
			return groups[i].key.currency < groups[j].key.currency
		}
		return strings.ToLower(groups[i].supplierName) < strings.ToLower(groups[j].supplierName)
	})

	batchID := uuid.New().String()
	now := time.Now().UTC().Format(time.RFC3339)
	title := strings.TrimSpace(input.Title)
	if title == "" {
		if strings.TrimSpace(input.BatchMonth) != "" {
			title = fmt.Sprintf("Monthly Import Payment Approval - %s", strings.TrimSpace(input.BatchMonth))
		} else {
			title = "Monthly Import Payment Approval Batch"
		}
	}

	err := transactions.WithinTx(context.Background(), r.db, func(tx *sql.Tx) error {
		batchNum, bErr := r.nextApprovalBatchNumber(tx, payDate)
		if bErr != nil {
			return bErr
		}
		if _, err := tx.Exec(`
			INSERT INTO payment_approval_batches (
				id, batch_number, batch_month, title, status, notes, created_by, created_at, updated_at
			) VALUES (?, ?, ?, ?, 'DRAFT', ?, ?, ?, ?)`,
			batchID, batchNum, strings.TrimSpace(input.BatchMonth), title, strings.TrimSpace(input.Notes), user, now, now,
		); err != nil {
			return fmt.Errorf("insert approval batch: %w", err)
		}

		affectedPOs := make(map[string]bool)
		for _, g := range groups {
			voucherNum, vErr := r.nextPaymentVoucherNumber(tx, payDate)
			if vErr != nil {
				return vErr
			}
			paymentID := uuid.New().String()

			var benName, benBank, benAcct, benSwift, benIBAN string
			_ = tx.QueryRow(`
				SELECT COALESCE(NULLIF(beneficiary_name, ''), supplier_name), COALESCE(bank_name, ''),
				       COALESCE(account_no, ''), COALESCE(swift_code, ''), COALESCE(iban, '')
				FROM suppliers WHERE id = ?`, g.key.supplierID).Scan(
				&benName, &benBank, &benAcct, &benSwift, &benIBAN,
			)

			payType := "SINGLE_INVOICE"
			if len(g.items) > 1 {
				payType = "MULTI_INVOICE_BATCH"
			}

			var inrEq sql.NullFloat64
			if g.key.currency == "INR" {
				inrEq = sql.NullFloat64{Float64: round2(g.total), Valid: true}
			}

			if _, err := tx.Exec(`
				INSERT INTO payments (
					id, voucher_number, payment_date, supplier_id, payment_type, payment_mode,
					currency, exchange_rate, inr_equivalent, total_amount,
					bank_account_id, bank_name, bank_account_no, reference_number,
					bank_charges_bearer, bank_charges_amount,
					beneficiary_name, beneficiary_bank, beneficiary_account, beneficiary_swift, beneficiary_iban,
					approval_batch_id, status, notes, created_by, prepared_by, created_at, updated_at
				) VALUES (?, ?, ?, ?, ?, ?, ?, 1.0, ?, ?, ?, ?, ?, '', 'OUR', 0.0, ?, ?, ?, ?, ?, ?, 'DRAFT', ?, ?, ?, ?, ?)`,
				paymentID, voucherNum, payDate, g.key.supplierID, payType, payMode,
				g.key.currency, inrEq, round2(g.total),
				nullableString(bankAccountID), bankName, bankAccountNo,
				benName, benBank, benAcct, benSwift, benIBAN,
				batchID, fmt.Sprintf("Batch %s (%s)", batchNum, strings.TrimSpace(input.BatchMonth)),
				user, user, now, now,
			); err != nil {
				return fmt.Errorf("insert batch draft voucher: %w", err)
			}

			for _, item := range g.items {
				allocID := uuid.New().String()
				if _, err := tx.Exec(`
					INSERT INTO payment_allocations (
						id, payment_id, po_id, invoice_id, shipment_id,
						gross_amount, advance_adjusted, deductions, net_paid_amount, notes
					) VALUES (?, ?, ?, ?, ?, ?, 0.0, 0.0, ?, ?)`,
					allocID, paymentID, nullableString(item.linkedPOID), item.invoiceID, item.shipmentID,
					round2(item.pending), round2(item.pending), fmt.Sprintf("Monthly approval batch %s", batchNum),
				); err != nil {
					return fmt.Errorf("insert batch allocation: %w", err)
				}
				if item.linkedPOID != "" {
					affectedPOs[item.linkedPOID] = true
				}
			}
		}

		for poID := range affectedPOs {
			if err := r.syncPOMilestonesAndStatus(tx, poID, now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return models.ApprovalBatch{}, err
	}

	batch, err := r.GetApprovalBatchByID(batchID)
	if err != nil {
		return models.ApprovalBatch{}, err
	}
	batch.SkippedInvoices = skipped
	return batch, nil
}

// GetApprovalBatchByID loads an approval batch with its linked vouchers and currency totals.
func (r *PaymentPORepository) GetApprovalBatchByID(batchID string) (models.ApprovalBatch, error) {
	var b models.ApprovalBatch
	err := r.db.QueryRow(`
		SELECT id, batch_number, batch_month, title, status, COALESCE(notes, ''),
		       COALESCE(created_by, ''), COALESCE(approved_by, ''), COALESCE(approved_at, ''),
		       created_at, updated_at
		FROM payment_approval_batches
		WHERE id = ?`, strings.TrimSpace(batchID)).Scan(
		&b.ID, &b.BatchNumber, &b.BatchMonth, &b.Title, &b.Status, &b.Notes,
		&b.CreatedBy, &b.ApprovedBy, &b.ApprovedAt, &b.CreatedAt, &b.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return models.ApprovalBatch{}, fmt.Errorf("approval batch %q not found", batchID)
		}
		return models.ApprovalBatch{}, fmt.Errorf("get approval batch: %w", err)
	}

	rows, err := r.db.Query(`
		SELECT id FROM payments
		WHERE approval_batch_id = ? AND deleted_at IS NULL
		ORDER BY voucher_number ASC`, b.ID)
	if err != nil {
		return models.ApprovalBatch{}, err
	}
	var payIDs []string
	for rows.Next() {
		var pid string
		if sErr := rows.Scan(&pid); sErr == nil {
			payIDs = append(payIDs, pid)
		}
	}
	rows.Close()

	supSet := make(map[string]bool)
	currMap := make(map[string]*models.PaymentCurrencyTotal)
	for _, pid := range payIDs {
		p, pErr := r.GetPaymentByID(pid)
		if pErr != nil {
			continue
		}
		b.Vouchers = append(b.Vouchers, p)
		b.VoucherCount++
		switch p.Status {
		case "PROCESSED":
			b.ProcessedCount++
		case "DRAFT":
			b.DraftCount++
		}
		if p.Status != "CANCELLED" {
			supSet[p.SupplierID] = true
			b.InvoiceCount += len(p.Allocations)
			nc := normalizePaymentCurrency(p.Currency)
			ct, ok := currMap[nc]
			if !ok {
				ct = &models.PaymentCurrencyTotal{Currency: nc}
				currMap[nc] = ct
			}
			ct.Count++
			ct.TotalAmount = round2(ct.TotalAmount + p.TotalAmount)
			if p.INREquivalent != nil {
				ct.RatedINREquivalent = round2(ct.RatedINREquivalent + *p.INREquivalent)
			} else if nc != "INR" {
				ct.UnratedCount++
			}
		}
	}
	b.SupplierCount = len(supSet)
	for _, ct := range currMap {
		b.CurrencyTotals = append(b.CurrencyTotals, *ct)
	}
	sort.Slice(b.CurrencyTotals, func(i, j int) bool {
		ri := currencyOrderRank(b.CurrencyTotals[i].Currency)
		rj := currencyOrderRank(b.CurrencyTotals[j].Currency)
		if ri != rj {
			return ri < rj
		}
		return b.CurrencyTotals[i].Currency < b.CurrencyTotals[j].Currency
	})

	if b.Status != "CANCELLED" && b.VoucherCount > 0 && b.DraftCount == 0 && b.ProcessedCount > 0 {
		b.Status = "COMPLETED"
	}

	return b, nil
}

// ListApprovalBatches returns all Monthly Approval Batches ordered newest first.
func (r *PaymentPORepository) ListApprovalBatches() ([]models.ApprovalBatch, error) {
	rows, err := r.db.Query(`SELECT id FROM payment_approval_batches ORDER BY created_at DESC, batch_number DESC`)
	if err != nil {
		return nil, fmt.Errorf("list approval batches: %w", err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if sErr := rows.Scan(&id); sErr == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()

	var out []models.ApprovalBatch
	for _, id := range ids {
		b, bErr := r.GetApprovalBatchByID(id)
		if bErr == nil {
			out = append(out, b)
		}
	}
	return out, nil
}

// GetApprovalBatchAnnexure builds the consolidated multi-supplier approval annexure for a batch.
func (r *PaymentPORepository) GetApprovalBatchAnnexure(batchID string) (models.ApprovalBatchAnnexure, error) {
	batch, err := r.GetApprovalBatchByID(batchID)
	if err != nil {
		return models.ApprovalBatchAnnexure{}, err
	}

	var companyName, iec, gstin, pan, addr1, addr2, city, state, postal, country, logoData string
	_ = r.db.QueryRow(`
		SELECT COALESCE(name, ''), COALESCE(iec_code, ''), COALESCE(gstin, ''), COALESCE(pan, ''),
		       COALESCE(address_line1, ''), COALESCE(address_line2, ''), COALESCE(city, ''),
		       COALESCE(state, ''), COALESCE(postal_code, ''), COALESCE(country, ''), COALESCE(logo_data, '')
		FROM company_profile LIMIT 1`).Scan(
		&companyName, &iec, &gstin, &pan, &addr1, &addr2, &city, &state, &postal, &country, &logoData,
	)
	if strings.TrimSpace(companyName) == "" {
		companyName = "Primary Company"
	}
	var addrParts []string
	for _, p := range []string{addr1, addr2, city, state, postal, country} {
		if t := strings.TrimSpace(p); t != "" {
			addrParts = append(addrParts, t)
		}
	}

	annex := models.ApprovalBatchAnnexure{
		BatchID:          batch.ID,
		BatchNumber:      batch.BatchNumber,
		BatchMonth:       batch.BatchMonth,
		Title:            batch.Title,
		Status:           batch.Status,
		GeneratedDate:    time.Now().Format("2006-01-02"),
		RemitterCompany:  companyName,
		RemitterAddress:  strings.Join(addrParts, ", "),
		RemitterIEC:      iec,
		RemitterGSTIN:    gstin,
		RemitterPAN:      pan,
		RemitterLogoData: logoData,
		CurrencyTotals:   batch.CurrencyTotals,
		Notes:            batch.Notes,
		PreparedBy:       batch.CreatedBy,
		CheckedBy:        "Finance Manager",
		ApprovedBy:       batch.ApprovedBy,
	}
	if strings.TrimSpace(annex.ApprovedBy) == "" {
		annex.ApprovedBy = "Authorized Signatory"
	}

	sl := 0
	for _, v := range batch.Vouchers {
		if v.Status == "CANCELLED" {
			continue
		}
		missingSwift := strings.TrimSpace(v.BeneficiarySWIFT) == ""
		var subGross, subNet float64
		for _, alloc := range v.Allocations {
			sl++
			var desc, invDate, blNum, boeNum string
			if strings.TrimSpace(alloc.InvoiceID) != "" {
				_ = r.db.QueryRow(`
					SELECT COALESCE(NULLIF(TRIM(s.report_description), ''), s.goods_category, ''),
					       COALESCE(s.invoice_date, ''), COALESCE(s.bl_awb_number, ''), COALESCE(bd.be_number, '')
					FROM invoices inv
					JOIN shipments s ON s.id = inv.shipment_id
					LEFT JOIN boe_details bd ON bd.id = s.boe_id
					WHERE inv.id = ?`, alloc.InvoiceID).Scan(&desc, &invDate, &blNum, &boeNum)
			}
			annex.Rows = append(annex.Rows, models.ApprovalBatchAnnexureRow{
				SlNo:                sl,
				VoucherNumber:       v.VoucherNumber,
				VoucherStatus:       v.Status,
				SupplierName:        v.SupplierName,
				Description:         desc,
				InvoiceNumber:       alloc.InvoiceNumber,
				InvoiceDate:         invDate,
				BLAWBNumber:         blNum,
				BOENumber:           boeNum,
				Currency:            v.Currency,
				GrossAmount:         alloc.GrossAmount,
				AdvanceAdjusted:     alloc.AdvanceAdjusted,
				Deductions:          alloc.Deductions,
				NetAmount:           alloc.NetPaidAmount,
				BeneficiaryBank:     v.BeneficiaryBank,
				BeneficiarySWIFT:    v.BeneficiarySWIFT,
				MissingSwiftWarning: missingSwift,
			})
			subGross = round2(subGross + alloc.GrossAmount)
			subNet = round2(subNet + alloc.NetPaidAmount)
		}

		annex.SupplierSubtotals = append(annex.SupplierSubtotals, models.ApprovalBatchSupplierSubtotal{
			VoucherID:           v.ID,
			VoucherNumber:       v.VoucherNumber,
			VoucherStatus:       v.Status,
			SupplierID:          v.SupplierID,
			SupplierName:        v.SupplierName,
			Currency:            v.Currency,
			InvoiceCount:        len(v.Allocations),
			TotalGrossAmount:    subGross,
			TotalNetAmount:      subNet,
			BeneficiaryName:     v.BeneficiaryName,
			BeneficiaryBank:     v.BeneficiaryBank,
			BeneficiaryAccount:  v.BeneficiaryAccount,
			BeneficiarySWIFT:    v.BeneficiarySWIFT,
			MissingSwiftWarning: missingSwift,
		})
	}

	return annex, nil
}

// ApproveApprovalBatch marks a DRAFT approval batch as APPROVED.
func (r *PaymentPORepository) ApproveApprovalBatch(batchID, approver string) (models.ApprovalBatch, error) {
	id := strings.TrimSpace(batchID)
	now := time.Now().UTC().Format(time.RFC3339)

	var status string
	if err := r.db.QueryRow(`SELECT status FROM payment_approval_batches WHERE id = ?`, id).Scan(&status); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return models.ApprovalBatch{}, fmt.Errorf("approval batch %q not found", batchID)
		}
		return models.ApprovalBatch{}, err
	}
	if status == "CANCELLED" {
		return models.ApprovalBatch{}, errors.New("cannot approve a cancelled batch")
	}
	if _, err := r.db.Exec(`
		UPDATE payment_approval_batches
		SET status = 'APPROVED', approved_by = ?, approved_at = ?, updated_at = ?
		WHERE id = ?`, approver, now, now, id); err != nil {
		return models.ApprovalBatch{}, fmt.Errorf("approve batch: %w", err)
	}
	return r.GetApprovalBatchByID(id)
}

// CancelApprovalBatch cancels an approval batch and all its DRAFT vouchers (fails if any voucher is already PROCESSED).
func (r *PaymentPORepository) CancelApprovalBatch(batchID, reason, actor string) (models.ApprovalBatch, error) {
	id := strings.TrimSpace(batchID)
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return models.ApprovalBatch{}, errors.New("cancellation reason is required")
	}
	now := time.Now().UTC().Format(time.RFC3339)

	err := transactions.WithinTx(context.Background(), r.db, func(tx *sql.Tx) error {
		var status string
		if err := tx.QueryRow(`SELECT status FROM payment_approval_batches WHERE id = ?`, id).Scan(&status); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("approval batch %q not found", batchID)
			}
			return err
		}
		if status == "CANCELLED" {
			return errors.New("approval batch is already cancelled")
		}

		var processedCount int
		_ = tx.QueryRow(`
			SELECT COUNT(*) FROM payments
			WHERE approval_batch_id = ? AND deleted_at IS NULL AND status = 'PROCESSED'`, id).Scan(&processedCount)
		if processedCount > 0 {
			return errors.New("cannot cancel batch: one or more vouchers are already PROCESSED; cancel them individually first")
		}

		poRows, _ := tx.Query(`
			SELECT DISTINCT COALESCE(NULLIF(pa.po_id, ''), NULLIF(inv.po_id, ''), NULLIF(s.po_id, ''), '')
			FROM payment_allocations pa
			JOIN payments p ON p.id = pa.payment_id
			LEFT JOIN invoices inv ON inv.id = pa.invoice_id
			LEFT JOIN shipments s ON s.id = inv.shipment_id
			WHERE p.approval_batch_id = ? AND p.deleted_at IS NULL`, id)
		var affectedPOs []string
		if poRows != nil {
			for poRows.Next() {
				var pid string
				if sErr := poRows.Scan(&pid); sErr == nil && pid != "" {
					affectedPOs = append(affectedPOs, pid)
				}
			}
			poRows.Close()
		}

		if _, err := tx.Exec(`
			UPDATE payments
			SET status = 'CANCELLED', cancelled_at = ?, cancelled_by = ?, cancel_reason = ?, updated_at = ?
			WHERE approval_batch_id = ? AND deleted_at IS NULL AND status = 'DRAFT'`,
			now, actor, reason, now, id); err != nil {
			return fmt.Errorf("cancel batch vouchers: %w", err)
		}

		if _, err := tx.Exec(`
			UPDATE payment_approval_batches
			SET status = 'CANCELLED', updated_at = ?
			WHERE id = ?`, now, id); err != nil {
			return fmt.Errorf("cancel approval batch: %w", err)
		}

		for _, pid := range affectedPOs {
			if err := r.syncPOMilestonesAndStatus(tx, pid, now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return models.ApprovalBatch{}, err
	}
	return r.GetApprovalBatchByID(id)
}
