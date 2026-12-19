package repositories

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/janayuv/import-manager-next/backend/database/transactions"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/validation"
)

const shipmentBOEFinalizedExpr = `CASE
	WHEN TRIM(COALESCE(s.customs_ooc_date,'')) != '' THEN 1
	WHEN EXISTS (
		SELECT 1 FROM boe_details bd
		WHERE bd.deleted_at IS NULL
		  AND (
		      bd.id = s.boe_id
		      OR EXISTS (
		          SELECT 1 FROM boe_calculations bc
		          WHERE bc.shipment_id = s.id AND bc.boe_id = bd.id AND bc.deleted_at IS NULL
		      )
		  )
		  AND (
		      UPPER(TRIM(COALESCE(bd.boe_stage,''))) = 'FINAL_COPY'
		      OR TRIM(COALESCE(bd.final_copy_date,'')) != ''
		      OR TRIM(COALESCE(bd.ooc_date,'')) != ''
		  )
	) THEN 1
	WHEN EXISTS (
		SELECT 1 FROM boe_calculations bc
		WHERE bc.shipment_id = s.id
		  AND bc.deleted_at IS NULL
		  AND LOWER(TRIM(COALESCE(bc.status,''))) IN ('reconciled', 'closed', 'finalized')
	) THEN 1
	ELSE 0
END`

// ShipmentRepository manages persistence for shipments, linked inspection views, and import logs.
type ShipmentRepository struct {
	db *sql.DB
}

// NewShipmentRepository constructs a ShipmentRepository bound to db.
func NewShipmentRepository(db *sql.DB) *ShipmentRepository {
	return &ShipmentRepository{db: db}
}

var allowedShipmentSortCols = map[string]string{
	"id":            "s.id",
	"invoiceNumber": "s.invoice_number",
	"invoiceDate":   "s.invoice_date",
	"invoiceValue":  "s.invoice_value",
	"supplierName":  "sup.supplier_name",
	"status":        "s.status",
	"eta":           "s.eta",
}

// List returns filtered, sorted, paginated active (non-soft-deleted) shipments.
func (r *ShipmentRepository) List(req models.ShipmentPageRequest) (models.ShipmentPage, error) {
	page := req.Page
	if page < 1 {
		page = 1
	}
	size := req.PageSize
	if size <= 0 {
		size = 10
	}
	if size > 500 {
		size = 500
	}

	sortCol := allowedShipmentSortCols[req.SortBy]
	if sortCol == "" {
		sortCol = "s.invoice_date"
	}
	sortDir := "DESC"
	if strings.EqualFold(req.SortDir, "asc") {
		sortDir = "ASC"
	}

	where := []string{"s.deleted_at IS NULL"}
	var args []any

	if q := strings.TrimSpace(req.Search); q != "" {
		like := "%" + q + "%"
		where = append(where, "(s.id LIKE ? OR s.invoice_number LIKE ? OR COALESCE(sup.supplier_name,'') LIKE ? OR COALESCE(s.bl_awb_number,'') LIKE ? OR COALESCE(s.vessel_name,'') LIKE ?)")
		args = append(args, like, like, like, like, like)
	}
	if sid := strings.TrimSpace(req.SupplierID); sid != "" {
		where = append(where, "s.supplier_id = ?")
		args = append(args, sid)
	}
	if st := strings.TrimSpace(req.Status); st != "" {
		where = append(where, "LOWER(COALESCE(s.status,'')) = LOWER(?)")
		args = append(args, st)
	}
	if req.FrozenOnly {
		where = append(where, "s.is_frozen = 1")
	}

	whereSQL := strings.Join(where, " AND ")

	var total int
	if err := r.db.QueryRow(`
		SELECT COUNT(*)
		FROM shipments s
		LEFT JOIN suppliers sup ON sup.id = s.supplier_id
		WHERE `+whereSQL, args...).Scan(&total); err != nil {
		return models.ShipmentPage{}, fmt.Errorf("count shipments: %w", err)
	}

	query := fmt.Sprintf(`
		SELECT s.id, s.supplier_id, COALESCE(sup.supplier_name,''), s.invoice_number, s.invoice_date,
		       s.goods_category, s.invoice_value, s.invoice_currency, s.incoterm,
		       COALESCE(s.shipment_mode,''), COALESCE(s.shipment_type,''),
		       COALESCE(s.bl_awb_number,''), COALESCE(s.bl_awb_date,''),
		       COALESCE(s.vessel_name,''), COALESCE(s.container_number,''),
		       COALESCE(s.gross_weight_kg,0), COALESCE(s.etd,''), COALESCE(s.eta,''),
		       COALESCE(s.planned_etd,''), COALESCE(s.actual_etd,''),
		       COALESCE(s.planned_eta,''), COALESCE(s.revised_eta,''), COALESCE(s.actual_eta,''),
		       COALESCE(s.vessel_discharge_date,''), COALESCE(s.customs_ooc_date,''),
		       COALESCE(s.factory_delivery_date,''), COALESCE(s.empty_return_date,''),
		       COALESCE(s.boe_id,''), COALESCE(s.forwarder_name,''), COALESCE(s.cha_name,''),
		       COALESCE(s.do_number,''), COALESCE(s.do_release_date,''),
		       COALESCE(s.do_status,'PENDING'), COALESCE(s.freight_liner_charge_status,'PENDING'),
		       COALESCE(s.freight_liner_paid_date,''), COALESCE(s.freight_liner_notes,''),
		       COALESCE(s.status,'docs-rcvd'), COALESCE(s.date_of_delivery,''),
		       s.is_frozen, `+shipmentBOEFinalizedExpr+`, COALESCE(s.created_at,'')
		FROM shipments s
		LEFT JOIN suppliers sup ON sup.id = s.supplier_id
		WHERE %s
		ORDER BY %s %s, s.id DESC
		LIMIT ? OFFSET ?`, whereSQL, sortCol, sortDir)

	listArgs := append(append([]any{}, args...), size, (page-1)*size)
	rows, err := r.db.Query(query, listArgs...)
	if err != nil {
		return models.ShipmentPage{}, fmt.Errorf("query shipments: %w", err)
	}
	defer rows.Close()

	var items []models.Shipment
	for rows.Next() {
		var sh models.Shipment
		if err := scanShipmentRow(rows, &sh); err != nil {
			return models.ShipmentPage{}, err
		}
		items = append(items, sh)
	}
	return models.ShipmentPage{
		Items:      items,
		TotalCount: total,
		Page:       page,
		PageSize:   size,
	}, rows.Err()
}

// GetByID fetches an active shipment joined with supplier name.
func (r *ShipmentRepository) GetByID(id string) (models.Shipment, error) {
	row := r.db.QueryRow(`
		SELECT s.id, s.supplier_id, COALESCE(sup.supplier_name,''), s.invoice_number, s.invoice_date,
		       s.goods_category, s.invoice_value, s.invoice_currency, s.incoterm,
		       COALESCE(s.shipment_mode,''), COALESCE(s.shipment_type,''),
		       COALESCE(s.bl_awb_number,''), COALESCE(s.bl_awb_date,''),
		       COALESCE(s.vessel_name,''), COALESCE(s.container_number,''),
		       COALESCE(s.gross_weight_kg,0), COALESCE(s.etd,''), COALESCE(s.eta,''),
		       COALESCE(s.planned_etd,''), COALESCE(s.actual_etd,''),
		       COALESCE(s.planned_eta,''), COALESCE(s.revised_eta,''), COALESCE(s.actual_eta,''),
		       COALESCE(s.vessel_discharge_date,''), COALESCE(s.customs_ooc_date,''),
		       COALESCE(s.factory_delivery_date,''), COALESCE(s.empty_return_date,''),
		       COALESCE(s.boe_id,''), COALESCE(s.forwarder_name,''), COALESCE(s.cha_name,''),
		       COALESCE(s.do_number,''), COALESCE(s.do_release_date,''),
		       COALESCE(s.do_status,'PENDING'), COALESCE(s.freight_liner_charge_status,'PENDING'),
		       COALESCE(s.freight_liner_paid_date,''), COALESCE(s.freight_liner_notes,''),
		       COALESCE(s.status,'docs-rcvd'), COALESCE(s.date_of_delivery,''),
		       s.is_frozen, `+shipmentBOEFinalizedExpr+`, COALESCE(s.created_at,'')
		FROM shipments s
		LEFT JOIN suppliers sup ON sup.id = s.supplier_id
		WHERE s.id = ? AND s.deleted_at IS NULL`, strings.TrimSpace(id))
	var sh models.Shipment
	if err := scanShipmentRow(row, &sh); errors.Is(err, sql.ErrNoRows) {
		return models.Shipment{}, fmt.Errorf("shipment %q not found", id)
	} else if err != nil {
		return models.Shipment{}, err
	}
	return sh, nil
}

// FindDuplicate finds an active shipment with the same supplierID and case-insensitive invoiceNumber.
func (r *ShipmentRepository) FindDuplicate(supplierID, invoiceNumber, excludeID string) (*models.Shipment, error) {
	sid := strings.TrimSpace(supplierID)
	inv := strings.TrimSpace(invoiceNumber)
	if sid == "" || inv == "" {
		return nil, nil
	}
	exc := strings.TrimSpace(excludeID)
	var id string
	var err error
	if exc != "" {
		err = r.db.QueryRow(`
			SELECT id FROM shipments
			WHERE deleted_at IS NULL
			  AND id <> ?
			  AND supplier_id = ?
			  AND LOWER(TRIM(invoice_number)) = LOWER(TRIM(?))
			LIMIT 1`, exc, sid, inv).Scan(&id)
	} else {
		err = r.db.QueryRow(`
			SELECT id FROM shipments
			WHERE deleted_at IS NULL
			  AND supplier_id = ?
			  AND LOWER(TRIM(invoice_number)) = LOWER(TRIM(?))
			LIMIT 1`, sid, inv).Scan(&id)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	existing, err := r.GetByID(id)
	if err != nil {
		return nil, err
	}
	return &existing, nil
}

// NextID returns the next sequential SHP-XXX identifier.
func (r *ShipmentRepository) NextID() (string, error) {
	rows, err := r.db.Query(`SELECT id FROM shipments WHERE id LIKE 'SHP-%'`)
	if err != nil {
		return "", err
	}
	defer rows.Close()

	maxNum := 0
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return "", err
		}
		if n, err := strconv.Atoi(strings.TrimPrefix(id, "SHP-")); err == nil && n > maxNum {
			maxNum = n
		}
	}
	return fmt.Sprintf("SHP-%03d", maxNum+1), rows.Err()
}

// Create inserts a shipment row.
func (r *ShipmentRepository) Create(in models.ShipmentInput) (models.Shipment, error) {
	id := strings.TrimSpace(in.ID)
	if id == "" {
		var err error
		id, err = r.NextID()
		if err != nil {
			return models.Shipment{}, err
		}
	}
	now := time.Now().UTC().Format(time.RFC3339)

	plannedETD := in.PlannedETD
	if plannedETD == "" {
		plannedETD = in.ETD
	}
	actualETD := in.ActualETD
	plannedETA := in.PlannedETA
	if plannedETA == "" {
		plannedETA = in.ETA
	}
	revisedETA := in.RevisedETA
	actualETA := in.ActualETA
	vesselDischarge := in.VesselDischargeDate
	customsOOC := in.CustomsOOCDate
	factoryDelivery := in.FactoryDeliveryDate
	if factoryDelivery == "" {
		factoryDelivery = in.DateOfDelivery
	}
	emptyReturn := in.EmptyReturnDate

	legacyETD := in.ETD
	if legacyETD == "" {
		legacyETD = plannedETD
	}
	legacyETA := in.ETA
	if legacyETA == "" {
		legacyETA = plannedETA
	}
	legacyDelivery := in.DateOfDelivery
	if legacyDelivery == "" {
		legacyDelivery = factoryDelivery
	}

	if err := NormalizeShipmentClearanceFields(&in, true); err != nil {
		return models.Shipment{}, err
	}

	err := transactions.WithinTx(context.Background(), r.db, func(tx *sql.Tx) error {
		if in.BOEID != "" {
			if err := EnsureActiveBOEAvailable(tx, in.BOEID, id); err != nil {
				return err
			}
		}
		_, execErr := tx.Exec(`
			INSERT INTO shipments (
				id, supplier_id, invoice_number, invoice_date, goods_category,
				invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type,
				bl_awb_number, bl_awb_date, vessel_name, container_number, gross_weight_kg,
				etd, eta, planned_etd, actual_etd, planned_eta, revised_eta, actual_eta,
				vessel_discharge_date, customs_ooc_date, factory_delivery_date, empty_return_date,
				boe_id, forwarder_name, cha_name, do_number, do_release_date,
				do_status, freight_liner_charge_status, freight_liner_paid_date, freight_liner_notes,
				status, date_of_delivery, is_frozen, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?)`,
			id, in.SupplierID, in.InvoiceNumber, in.InvoiceDate, in.GoodsCategory,
			in.InvoiceValue, in.InvoiceCurrency, in.Incoterm, nullIfEmpty(in.ShipmentMode), nullIfEmpty(in.ShipmentType),
			nullIfEmpty(in.BLAWBNumber), nullIfEmpty(in.BLAWBDate), nullIfEmpty(in.VesselName), nullIfEmpty(in.ContainerNumber), in.GrossWeightKg,
			nullIfEmpty(legacyETD), nullIfEmpty(legacyETA), nullIfEmpty(plannedETD), nullIfEmpty(actualETD),
			nullIfEmpty(plannedETA), nullIfEmpty(revisedETA), nullIfEmpty(actualETA),
			nullIfEmpty(vesselDischarge), nullIfEmpty(customsOOC), nullIfEmpty(factoryDelivery), nullIfEmpty(emptyReturn),
			nullIfEmpty(in.BOEID), in.ForwarderName, in.CHAName,
			in.DONumber, in.DOReleaseDate,
			in.DOStatus, in.FreightLinerChargeStatus, in.FreightLinerPaidDate, in.FreightLinerNotes,
			in.Status, nullIfEmpty(legacyDelivery), now, now,
		)
		if execErr != nil {
			return fmt.Errorf("insert shipment %s: %w", id, execErr)
		}
		return nil
	})
	if err != nil {
		return models.Shipment{}, err
	}

	crepo := NewContainerRepository(r.db)
	if len(in.Containers) > 0 {
		for _, c := range in.Containers {
			c.ShipmentID = id
			_, _ = crepo.Create(c)
		}
	} else if strings.TrimSpace(in.ContainerNumber) != "" {
		st := "40FT"
		if strings.Contains(strings.ToUpper(in.ShipmentType), "LCL") {
			st = "LCL"
		}
		_, _ = crepo.Create(models.ShipmentContainerInput{
			ShipmentID:        id,
			ContainerNumber:   strings.TrimSpace(in.ContainerNumber),
			ContainerSizeType: st,
			RouteType:         "DIRECT",
			DateOfDelivery:    in.DateOfDelivery,
		})
	}

	return r.GetByID(id)
}

// Update updates a non-deleted, non-frozen shipment row.
func (r *ShipmentRepository) Update(id string, in models.ShipmentInput) (models.Shipment, error) {
	plannedETD := in.PlannedETD
	if plannedETD == "" {
		plannedETD = in.ETD
	}
	actualETD := in.ActualETD
	plannedETA := in.PlannedETA
	if plannedETA == "" {
		plannedETA = in.ETA
	}
	revisedETA := in.RevisedETA
	actualETA := in.ActualETA
	vesselDischarge := in.VesselDischargeDate
	customsOOC := in.CustomsOOCDate
	factoryDelivery := in.FactoryDeliveryDate
	if factoryDelivery == "" {
		factoryDelivery = in.DateOfDelivery
	}
	emptyReturn := in.EmptyReturnDate

	legacyETD := in.ETD
	if legacyETD == "" {
		legacyETD = plannedETD
	}
	legacyETA := in.ETA
	if legacyETA == "" {
		legacyETA = plannedETA
	}
	legacyDelivery := in.DateOfDelivery
	if legacyDelivery == "" {
		legacyDelivery = factoryDelivery
	}

	cleanID := strings.TrimSpace(id)
	if err := NormalizeShipmentClearanceFields(&in, false); err != nil {
		return models.Shipment{}, err
	}

	nowUTC := time.Now().UTC().Format("2006-01-02 15:04:05")
	err := transactions.WithinTx(context.Background(), r.db, func(tx *sql.Tx) error {
		if in.BOEID != "" {
			if err := EnsureActiveBOEAvailable(tx, in.BOEID, cleanID); err != nil {
				return err
			}
		}
		res, execErr := tx.Exec(`
			UPDATE shipments SET
				supplier_id = ?,
				invoice_number = ?,
				invoice_date = ?,
				goods_category = ?,
				invoice_value = ?,
				invoice_currency = ?,
				incoterm = ?,
				shipment_mode = ?,
				shipment_type = ?,
				bl_awb_number = ?,
				bl_awb_date = ?,
				vessel_name = ?,
				container_number = ?,
				gross_weight_kg = ?,
				etd = ?,
				eta = ?,
				planned_etd = ?,
				actual_etd = ?,
				planned_eta = ?,
				revised_eta = ?,
				actual_eta = ?,
				vessel_discharge_date = ?,
				customs_ooc_date = ?,
				factory_delivery_date = ?,
				empty_return_date = ?,
				boe_id = COALESCE(NULLIF(?, ''), boe_id),
				forwarder_name = COALESCE(NULLIF(?, ''), forwarder_name),
				cha_name = COALESCE(NULLIF(?, ''), cha_name),
				do_number = COALESCE(NULLIF(?, ''), do_number),
				do_release_date = COALESCE(NULLIF(?, ''), do_release_date),
				do_status = COALESCE(NULLIF(?, ''), NULLIF(do_status, ''), 'PENDING'),
				freight_liner_charge_status = COALESCE(NULLIF(?, ''), NULLIF(freight_liner_charge_status, ''), 'PENDING'),
				freight_liner_paid_date = COALESCE(NULLIF(?, ''), freight_liner_paid_date),
				freight_liner_notes = COALESCE(NULLIF(?, ''), freight_liner_notes),
				status = ?,
				date_of_delivery = ?,
				updated_at = ?
			WHERE id = ? AND deleted_at IS NULL`,
			in.SupplierID, in.InvoiceNumber, in.InvoiceDate, in.GoodsCategory,
			in.InvoiceValue, in.InvoiceCurrency, in.Incoterm, nullIfEmpty(in.ShipmentMode), nullIfEmpty(in.ShipmentType),
			nullIfEmpty(in.BLAWBNumber), nullIfEmpty(in.BLAWBDate), nullIfEmpty(in.VesselName), nullIfEmpty(in.ContainerNumber), in.GrossWeightKg,
			nullIfEmpty(legacyETD), nullIfEmpty(legacyETA),
			nullIfEmpty(plannedETD), nullIfEmpty(actualETD),
			nullIfEmpty(plannedETA), nullIfEmpty(revisedETA), nullIfEmpty(actualETA),
			nullIfEmpty(vesselDischarge), nullIfEmpty(customsOOC), nullIfEmpty(factoryDelivery), nullIfEmpty(emptyReturn),
			in.BOEID, in.ForwarderName, in.CHAName,
			in.DONumber, in.DOReleaseDate,
			in.DOStatus, in.FreightLinerChargeStatus, in.FreightLinerPaidDate, in.FreightLinerNotes,
			in.Status, nullIfEmpty(legacyDelivery), nowUTC,
			cleanID,
		)
		if execErr != nil {
			return fmt.Errorf("update shipment %s: %w", id, execErr)
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			return fmt.Errorf("shipment %q not found", id)
		}
		if in.SyncContainers {
			if syncErr := syncShipmentContainersTx(tx, cleanID, in.Containers); syncErr != nil {
				return syncErr
			}
		}
		return nil
	})
	if err != nil {
		return models.Shipment{}, err
	}
	return r.GetByID(id)
}

func syncShipmentContainersTx(tx *sql.Tx, shipmentID string, inputs []models.ShipmentContainerInput) error {
	rows, err := tx.Query(`
		SELECT id, container_number, container_size_type, COALESCE(seal_number, ''),
		       route_type, delivery_status, free_days_allowed, storage_rate_per_day,
		       COALESCE(remarks, '')
		FROM shipment_containers
		WHERE shipment_id = ? AND deleted_at IS NULL
		ORDER BY created_at ASC, id ASC`, shipmentID)
	if err != nil {
		return fmt.Errorf("load shipment containers: %w", err)
	}

	type existingCont struct {
		ID         string
		Number     string
		SizeType   string
		SealNumber string
		RouteType  string
		Status     string
		FreeDays   int
		Rate       float64
		Remarks    string
	}
	var existingList []existingCont
	byID := make(map[string]existingCont)
	byNumber := make(map[string]existingCont)
	for rows.Next() {
		var c existingCont
		if sErr := rows.Scan(&c.ID, &c.Number, &c.SizeType, &c.SealNumber, &c.RouteType, &c.Status, &c.FreeDays, &c.Rate, &c.Remarks); sErr != nil {
			rows.Close()
			return fmt.Errorf("scan shipment container: %w", sErr)
		}
		existingList = append(existingList, c)
		byID[c.ID] = c
		byNumber[strings.ToLower(strings.TrimSpace(c.Number))] = c
	}
	if rErr := rows.Err(); rErr != nil {
		rows.Close()
		return rErr
	}
	rows.Close()

	normalized := make([]models.ShipmentContainerInput, len(inputs))
	seenInReq := make(map[string]bool, len(inputs))
	for i, cin := range inputs {
		num := strings.TrimSpace(cin.ContainerNumber)
		if num == "" {
			return errors.New("containerNumber is required for each container row")
		}
		if cin.FreeDaysAllowed < 0 {
			return fmt.Errorf("freeDaysAllowed cannot be negative for container %q", num)
		}
		if cin.StorageRatePerDay < 0 {
			return fmt.Errorf("storageRatePerDay cannot be negative for container %q", num)
		}
		var dErr error
		if cin.GateInDate, dErr = validation.NormalizeDate(cin.GateInDate); dErr != nil {
			return fmt.Errorf("invalid gateInDate for container %q: %w", num, dErr)
		}
		if cin.GateOutDate, dErr = validation.NormalizeDate(cin.GateOutDate); dErr != nil {
			return fmt.Errorf("invalid gateOutDate for container %q: %w", num, dErr)
		}
		if cin.DateOfDelivery, dErr = validation.NormalizeDate(cin.DateOfDelivery); dErr != nil {
			return fmt.Errorf("invalid dateOfDelivery for container %q: %w", num, dErr)
		}
		if cin.EmptyReturnDate, dErr = validation.NormalizeDate(cin.EmptyReturnDate); dErr != nil {
			return fmt.Errorf("invalid emptyReturnDate for container %q: %w", num, dErr)
		}
		numKey := strings.ToLower(num)
		if seenInReq[numKey] {
			return fmt.Errorf("duplicate container number %q in request", num)
		}
		seenInReq[numKey] = true
		cin.ContainerNumber = num
		normalized[i] = cin
	}

	// Match existing active rows by ID first, then remaining unmatched rows by lowercase ContainerNumber.
	matchedByIdx := make(map[int]existingCont, len(normalized))
	matchedIDs := make(map[string]bool, len(normalized))
	for i, cin := range normalized {
		cleanCID := strings.TrimSpace(cin.ID)
		if cleanCID != "" {
			if m, ok := byID[cleanCID]; ok {
				matchedByIdx[i] = m
				matchedIDs[m.ID] = true
			}
		}
	}
	for i, cin := range normalized {
		if _, already := matchedByIdx[i]; already {
			continue
		}
		numKey := strings.ToLower(cin.ContainerNumber)
		if m, ok := byNumber[numKey]; ok && !matchedIDs[m.ID] {
			matchedByIdx[i] = m
			matchedIDs[m.ID] = true
		}
	}

	now := time.Now().Format("2006-01-02 15:04:05")

	// Soft-delete omitted active containers and clear invoice_line_items.container_id links first
	// so any container number freed by deletion can be reused by subsequent updates/inserts.
	for _, ex := range existingList {
		if matchedIDs[ex.ID] {
			continue
		}
		if _, dErr := tx.Exec(`
			UPDATE shipment_containers
			SET deleted_at = ?, updated_at = ?
			WHERE id = ? AND shipment_id = ? AND deleted_at IS NULL`,
			now, now, ex.ID, shipmentID,
		); dErr != nil {
			return fmt.Errorf("soft delete container %s: %w", ex.ID, dErr)
		}
		if _, cErr := tx.Exec(`
			UPDATE invoice_line_items
			SET container_id = NULL
			WHERE container_id = ? AND deleted_at IS NULL`,
			ex.ID,
		); cErr != nil {
			return fmt.Errorf("clear invoice line links for container %s: %w", ex.ID, cErr)
		}
	}

	// Upsert matched and new containers.
	for i, cin := range normalized {
		if matched, hasMatch := matchedByIdx[i]; hasMatch {
			sizeType := strings.TrimSpace(cin.ContainerSizeType)
			if sizeType == "" {
				sizeType = matched.SizeType
			}
			freeDays := matched.FreeDays
			if cin.FreeDaysAllowed > 0 {
				freeDays = cin.FreeDaysAllowed
			}
			rate := matched.Rate
			if cin.StorageRatePerDay > 0 {
				rate = cin.StorageRatePerDay
			}
			seal := strings.TrimSpace(cin.SealNumber)
			if seal == "" {
				seal = matched.SealNumber
			}
			remarks := strings.TrimSpace(cin.Remarks)
			if remarks == "" {
				remarks = matched.Remarks
			}

			if _, uErr := tx.Exec(`
				UPDATE shipment_containers
				SET container_number = ?,
				    container_size_type = ?,
				    seal_number = ?,
				    free_days_allowed = ?,
				    storage_rate_per_day = ?,
				    remarks = ?,
				    updated_at = ?
				WHERE id = ? AND shipment_id = ? AND deleted_at IS NULL`,
				cin.ContainerNumber, sizeType, nullIfEmpty(seal),
				freeDays, rate, nullIfEmpty(remarks), now,
				matched.ID, shipmentID,
			); uErr != nil {
				return fmt.Errorf("update container %s: %w", matched.ID, uErr)
			}
			continue
		}

		newID := strings.TrimSpace(cin.ID)
		if newID == "" {
			newID = "CONT-" + uuid.New().String()[:8]
		}
		sizeType := strings.TrimSpace(cin.ContainerSizeType)
		if sizeType == "" {
			sizeType = "40FT"
		}
		routeType := strings.ToUpper(strings.TrimSpace(cin.RouteType))
		if routeType == "" {
			routeType = "DIRECT"
		}
		status := strings.ToUpper(strings.TrimSpace(cin.DeliveryStatus))
		if status == "" {
			if strings.TrimSpace(cin.DateOfDelivery) != "" {
				status = "DELIVERED"
			} else if routeType == "WAREHOUSE" && strings.TrimSpace(cin.GateInDate) != "" {
				status = "IN_WAREHOUSE"
			} else {
				status = "PENDING"
			}
		}
		whRate := cin.WarehouseStorageRatePerDay
		if whRate == 0 && cin.StorageRatePerDay > 0 {
			whRate = cin.StorageRatePerDay
		}

		if _, iErr := tx.Exec(`
			INSERT INTO shipment_containers (
				id, shipment_id, container_number, container_size_type,
				seal_number, route_type,
				warehouse_name, gate_in_date, gate_out_date,
				port_discharge_date, cfs_gate_in_date, cfs_gate_out_date, factory_gate_in_date,
				free_days_allowed, storage_rate_per_day,
				port_demurrage_free_days, port_demurrage_rate_per_day, port_demurrage_amount,
				cfs_ground_rent_free_days, cfs_ground_rent_rate_per_day, cfs_ground_rent_amount,
				shipping_line_detention_free_days, shipping_line_detention_rate_per_day, shipping_line_detention_amount,
				warehouse_storage_days, warehouse_storage_rate_per_day, warehouse_storage_amount,
				delivery_status, date_of_delivery,
				transporter_name, vehicle_number, lr_number, empty_return_date,
				remarks, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			newID, shipmentID, cin.ContainerNumber, sizeType,
			nullIfEmpty(cin.SealNumber), routeType,
			nullIfEmpty(cin.WarehouseName), nullIfEmpty(cin.GateInDate), nullIfEmpty(cin.GateOutDate),
			nullIfEmpty(cin.PortDischargeDate), nullIfEmpty(cin.CFSGateInDate), nullIfEmpty(cin.CFSGateOutDate), nullIfEmpty(cin.FactoryGateInDate),
			cin.FreeDaysAllowed, cin.StorageRatePerDay,
			cin.PortDemurrageFreeDays, cin.PortDemurrageRatePerDay, cin.PortDemurrageAmount,
			cin.CFSGroundRentFreeDays, cin.CFSGroundRentRatePerDay, cin.CFSGroundRentAmount,
			cin.ShippingLineDetentionFreeDays, cin.ShippingLineDetentionRatePerDay, cin.ShippingLineDetentionAmount,
			cin.WarehouseStorageDays, whRate, cin.WarehouseStorageAmount,
			status, nullIfEmpty(cin.DateOfDelivery),
			nullIfEmpty(cin.TransporterName), nullIfEmpty(cin.VehicleNumber), nullIfEmpty(cin.LRNumber), nullIfEmpty(cin.EmptyReturnDate),
			nullIfEmpty(cin.Remarks), now, now,
		); iErr != nil {
			return fmt.Errorf("insert container %s: %w", cin.ContainerNumber, iErr)
		}
	}

	// Recompute shipments.container_number summary from active containers.
	sumRows, err := tx.Query(`
		SELECT container_number
		FROM shipment_containers
		WHERE shipment_id = ? AND deleted_at IS NULL
		ORDER BY created_at ASC, id ASC`, shipmentID)
	if err != nil {
		return fmt.Errorf("load container summary: %w", err)
	}
	defer sumRows.Close()

	var numbers []string
	for sumRows.Next() {
		var n string
		if sErr := sumRows.Scan(&n); sErr != nil {
			return sErr
		}
		if trimmed := strings.TrimSpace(n); trimmed != "" {
			numbers = append(numbers, trimmed)
		}
	}
	if err := sumRows.Err(); err != nil {
		return err
	}

	summary := strings.Join(numbers, ", ")
	nowUTC := time.Now().UTC().Format("2006-01-02 15:04:05")
	if _, uErr := tx.Exec(`UPDATE shipments SET container_number = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL`, nullIfEmpty(summary), nowUTC, shipmentID); uErr != nil {
		return fmt.Errorf("update shipment container summary: %w", uErr)
	}
	return nil
}

// SetFrozen updates shipments.is_frozen.
func (r *ShipmentRepository) SetFrozen(id string, frozen bool) (models.Shipment, error) {
	val := 0
	if frozen {
		val = 1
	}
	nowUTC := time.Now().UTC().Format("2006-01-02 15:04:05")
	res, err := r.db.Exec(`UPDATE shipments SET is_frozen = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL`, val, nowUTC, strings.TrimSpace(id))
	if err != nil {
		return models.Shipment{}, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return models.Shipment{}, fmt.Errorf("shipment %q not found", id)
	}
	return r.GetByID(id)
}

// SetFrozenTx updates the commercial freeze flag on an active shipment inside an existing transaction.
func (r *ShipmentRepository) SetFrozenTx(tx *sql.Tx, id string, frozen bool) error {
	val := 0
	if frozen {
		val = 1
	}
	nowUTC := time.Now().UTC().Format("2006-01-02 15:04:05")
	res, err := tx.Exec(`UPDATE shipments SET is_frozen = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL`, val, nowUTC, strings.TrimSpace(id))
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("shipment %q not found", id)
	}
	return nil
}

// ResetDeliveryTx resets a shipment's delivery state back to in-transit (or targetStatus),
// clearing delivery/warehouse fields on its containers and resetting the Step 5 wizard activity.
func (r *ShipmentRepository) ResetDeliveryTx(tx *sql.Tx, shipmentID, targetStatus, nowUTC, nowLocal string) error {
	cleanID := strings.TrimSpace(shipmentID)
	status := strings.TrimSpace(targetStatus)
	if status == "" {
		status = "in-transit"
	}
	res, err := tx.Exec(`
		UPDATE shipments
		SET status = ?, date_of_delivery = NULL, factory_delivery_date = NULL, empty_return_date = NULL, updated_at = ?
		WHERE id = ? AND deleted_at IS NULL`,
		status, nowUTC, cleanID,
	)
	if err != nil {
		return fmt.Errorf("reset shipment delivery %s: %w", cleanID, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("shipment %q not found", cleanID)
	}
	if _, err := tx.Exec(`
		UPDATE shipment_containers
		SET route_type = 'DIRECT', delivery_status = 'PENDING',
		    date_of_delivery = NULL, warehouse_name = NULL,
		    gate_in_date = NULL, gate_out_date = NULL,
		    transporter_name = NULL, vehicle_number = NULL, lr_number = NULL,
		    empty_return_date = NULL, updated_at = ?
		WHERE shipment_id = ? AND deleted_at IS NULL`,
		nowLocal, cleanID,
	); err != nil {
		return fmt.Errorf("reset containers for shipment %s: %w", cleanID, err)
	}
	if _, err := tx.Exec(`
		UPDATE shipment_clearance_activities
		SET is_status_pinned = 0, status = 'PENDING', blocker_reason = NULL,
		    completed_at = NULL, completed_by = NULL, updated_at = ?
		WHERE shipment_id = ? AND activity_code = 'CARGO_ROUTING_AND_DELIVERY' AND deleted_at IS NULL`,
		nowUTC, cleanID,
	); err != nil {
		return fmt.Errorf("reset delivery activity for shipment %s: %w", cleanID, err)
	}
	if _, err := tx.Exec(`
		UPDATE shipment_clearance_workflows
		SET last_synced_at = ?, updated_at = ?
		WHERE shipment_id = ? AND deleted_at IS NULL`,
		nowUTC, nowUTC, cleanID,
	); err != nil {
		return fmt.Errorf("touch workflow sync for shipment %s: %w", cleanID, err)
	}
	return nil
}

// SoftDelete marks a shipment row as deleted.
func (r *ShipmentRepository) SoftDelete(id, userID string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := r.db.Exec(`UPDATE shipments SET deleted_at = ?, deleted_by = ? WHERE id = ? AND deleted_at IS NULL`, now, userID, strings.TrimSpace(id))
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("shipment %q not found", id)
	}
	return nil
}

// ReadyForDeliveryChange captures one shipment status transition performed by the ready-for-delivery sweep.
type ReadyForDeliveryChange struct {
	ShipmentID     string
	PreviousStatus string
	NewStatus      string
	UpdatedAt      string
	ReferenceDate  string
}

func istLocation() *time.Location {
	return time.FixedZone("IST", 19800)
}

// UpdateReadyForDelivery executes the 7-day BOE ready-for-delivery transition across eligible non-delivered shipments.
func (r *ShipmentRepository) UpdateReadyForDelivery(referenceDate string) (int64, error) {
	return r.UpdateReadyForDeliveryWithAudit(context.Background(), referenceDate, nil)
}

// UpdateReadyForDeliveryWithAudit atomically transitions eligible shipments to ready-dly, sets updated_at in UTC,
// uses Asia/Kolkata when referenceDate is blank, and invokes onChangedTx once per modified shipment inside the transaction.
func (r *ShipmentRepository) UpdateReadyForDeliveryWithAudit(
	ctx context.Context,
	referenceDate string,
	onChangedTx func(tx *sql.Tx, change ReadyForDeliveryChange) error,
) (int64, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	refDate := strings.TrimSpace(referenceDate)
	if refDate == "" {
		refDate = time.Now().In(istLocation()).Format("2006-01-02")
	}

	var updated int64
	err := transactions.WithinTx(ctx, r.db, func(tx *sql.Tx) error {
		rows, qErr := tx.QueryContext(ctx, `
			SELECT id, COALESCE(status, '')
			FROM shipments
			WHERE deleted_at IS NULL
			  AND is_frozen = 0
			  AND (date_of_delivery IS NULL OR TRIM(date_of_delivery) = '')
			  AND LOWER(COALESCE(status, '')) NOT IN ('delivered', 'ready-dly', 'cancelled', 'closed', 'completed')
			  AND EXISTS (
			      SELECT 1
			      FROM boe_calculations bc
			      JOIN boe_details bd ON bd.id = bc.boe_id
			      WHERE bc.shipment_id = shipments.id
			        AND bc.deleted_at IS NULL
			        AND bd.deleted_at IS NULL
			        AND COALESCE(bd.duty_paid, 0) > 0
			        AND bc.status != 'Awaiting BOE Data'
			        AND date(bd.be_date, '+7 days') <= date(?)
			  )
			ORDER BY id ASC`, refDate)
		if qErr != nil {
			return fmt.Errorf("query ready-dly candidates: %w", qErr)
		}

		type candidate struct {
			id         string
			prevStatus string
		}
		var candidates []candidate
		for rows.Next() {
			var c candidate
			if sErr := rows.Scan(&c.id, &c.prevStatus); sErr != nil {
				_ = rows.Close()
				return fmt.Errorf("scan ready-dly candidate: %w", sErr)
			}
			candidates = append(candidates, c)
		}
		if rErr := rows.Err(); rErr != nil {
			_ = rows.Close()
			return rErr
		}
		_ = rows.Close()

		nowUTC := time.Now().UTC().Format("2006-01-02 15:04:05")
		for _, c := range candidates {
			res, uErr := tx.ExecContext(ctx, `
				UPDATE shipments
				SET status = 'ready-dly',
				    updated_at = ?
				WHERE id = ?
				  AND deleted_at IS NULL
				  AND is_frozen = 0
				  AND LOWER(COALESCE(status, '')) NOT IN ('delivered', 'ready-dly', 'cancelled', 'closed', 'completed')`,
				nowUTC, c.id,
			)
			if uErr != nil {
				return fmt.Errorf("update ready-dly shipment %s: %w", c.id, uErr)
			}
			aff, _ := res.RowsAffected()
			if aff == 0 {
				continue
			}
			updated += aff
			if onChangedTx != nil {
				if aErr := onChangedTx(tx, ReadyForDeliveryChange{
					ShipmentID:     c.id,
					PreviousStatus: c.prevStatus,
					NewStatus:      "ready-dly",
					UpdatedAt:      nowUTC,
					ReferenceDate:  refDate,
				}); aErr != nil {
					return aErr
				}
			}
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("update ready-dly: %w", err)
	}
	return updated, nil
}

// GetDetail fetches a shipment plus linked invoices, BOE details, and expenses.
func (r *ShipmentRepository) GetDetail(id string) (models.ShipmentDetail, error) {
	sh, err := r.GetByID(id)
	if err != nil {
		return models.ShipmentDetail{}, err
	}
	detail := models.ShipmentDetail{Shipment: sh}

	invRepo := NewInvoiceRepository(r.db)
	allInvs, err := invRepo.ListByShipment(sh.ID)
	if err != nil {
		return models.ShipmentDetail{}, err
	}
	detail.Invoices = allInvs

	boeRows, err := r.db.Query(`
		SELECT bd.id, bd.be_number, bd.be_date, bd.location,
		       COALESCE(bd.duty_amount,0), COALESCE(bd.duty_paid,0),
		       COALESCE((
		           SELECT bc.status
		           FROM boe_calculations bc
		           WHERE bc.shipment_id = ? AND bc.boe_id = bd.id AND bc.deleted_at IS NULL
		           ORDER BY bc.created_at DESC, bc.id DESC
		           LIMIT 1
		       ), ''),
		       COALESCE(bd.boe_stage, 'FIRST_COPY')
		FROM boe_details bd
		WHERE bd.deleted_at IS NULL
		  AND (
		      bd.id = ?
		      OR EXISTS (
		          SELECT 1
		          FROM boe_calculations bc
		          WHERE bc.shipment_id = ? AND bc.boe_id = bd.id AND bc.deleted_at IS NULL
		      )
		  )
		ORDER BY bd.be_date DESC, bd.id DESC`, sh.ID, sh.BOEID, sh.ID)
	if err != nil {
		return models.ShipmentDetail{}, err
	}
	defer boeRows.Close()
	for boeRows.Next() {
		var b models.ShipmentLinkedBOE
		if err := boeRows.Scan(&b.ID, &b.BENumber, &b.BEDate, &b.Location, &b.DutyAmount, &b.DutyPaid, &b.ReconStatus, &b.BOEStage); err != nil {
			return models.ShipmentDetail{}, err
		}
		detail.BOEs = append(detail.BOEs, b)
	}
	if err := boeRows.Err(); err != nil {
		return models.ShipmentDetail{}, err
	}

	expRows, err := r.db.Query(`
		SELECT e.id, COALESCE(et.name, e.expense_type_id), e.amount,
		       COALESCE(NULLIF(e.total_amount_paise, 0)/100.0, ROUND(e.amount * (1.0 + (COALESCE(e.cgst_rate,0) + COALESCE(e.sgst_rate,0) + COALESCE(e.igst_rate,0)) / 100.0), 2)),
		       COALESCE(e.remarks,'')
		FROM expenses e
		LEFT JOIN expense_types et ON et.id = e.expense_type_id
		WHERE e.shipment_id = ? AND e.deleted_at IS NULL
		ORDER BY e.id DESC`, sh.ID)
	if err != nil {
		return models.ShipmentDetail{}, err
	}
	defer expRows.Close()
	for expRows.Next() {
		var ex models.ShipmentLinkedExpense
		if err := expRows.Scan(&ex.ID, &ex.ExpenseType, &ex.Amount, &ex.TotalAmount, &ex.Remarks); err != nil {
			return models.ShipmentDetail{}, err
		}
		detail.Expenses = append(detail.Expenses, ex)
	}

	crepo := NewContainerRepository(r.db)
	containers, err := crepo.ListByShipment(sh.ID)
	if err == nil && len(containers) > 0 {
		detail.Containers = containers
	} else {
		detail.Containers = []models.ShipmentContainer{}
	}

	return detail, nil
}

// RecordImportLog writes an audit entry into shipment_import_log.
func (r *ShipmentRepository) RecordImportLog(fileName string, total, inserted, skipped, errRows int, status string) {
	_, _ = r.db.Exec(`
		INSERT INTO shipment_import_log (file_name, total_rows, inserted_rows, skipped_rows, error_rows, status, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		fileName, total, inserted, skipped, errRows, status, time.Now().UTC().Format(time.RFC3339),
	)
}

func scanShipmentRow(row rowScanner, sh *models.Shipment) error {
	return row.Scan(
		&sh.ID, &sh.SupplierID, &sh.SupplierName, &sh.InvoiceNumber, &sh.InvoiceDate,
		&sh.GoodsCategory, &sh.InvoiceValue, &sh.InvoiceCurrency, &sh.Incoterm,
		&sh.ShipmentMode, &sh.ShipmentType, &sh.BLAWBNumber, &sh.BLAWBDate,
		&sh.VesselName, &sh.ContainerNumber, &sh.GrossWeightKg,
		&sh.ETD, &sh.ETA,
		&sh.PlannedETD, &sh.ActualETD,
		&sh.PlannedETA, &sh.RevisedETA, &sh.ActualETA,
		&sh.VesselDischargeDate, &sh.CustomsOOCDate,
		&sh.FactoryDeliveryDate, &sh.EmptyReturnDate,
		&sh.BOEID, &sh.ForwarderName, &sh.CHAName,
		&sh.DONumber, &sh.DOReleaseDate,
		&sh.DOStatus, &sh.FreightLinerChargeStatus,
		&sh.FreightLinerPaidDate, &sh.FreightLinerNotes,
		&sh.Status, &sh.DateOfDelivery, &sh.IsFrozen, &sh.IsBOEFinalized, &sh.CreatedAt,
	)
}

// RowQuerier abstracts *sql.DB and *sql.Tx for shared validation queries.
type RowQuerier interface {
	QueryRow(query string, args ...any) *sql.Row
}

var (
	allowedDOStatuses = map[string]bool{
		"PENDING":      true,
		"HOLD_CHARGES": true,
		"RELEASED":     true,
		"NOT_REQUIRED": true,
	}
	allowedFreightLinerStatuses = map[string]bool{
		"PENDING":      true,
		"PAID":         true,
		"NOT_REQUIRED": true,
	}
)

// NormalizeShipmentClearanceFields validates and normalizes DO, forwarder/CHA, and freight/liner fields on ShipmentInput.
func NormalizeShipmentClearanceFields(in *models.ShipmentInput, defaultPending bool) error {
	in.BOEID = strings.TrimSpace(in.BOEID)
	in.ForwarderName = strings.TrimSpace(in.ForwarderName)
	in.CHAName = strings.TrimSpace(in.CHAName)
	in.DONumber = strings.TrimSpace(in.DONumber)
	in.FreightLinerNotes = strings.TrimSpace(in.FreightLinerNotes)

	for _, ptr := range []*string{&in.DOReleaseDate, &in.FreightLinerPaidDate} {
		norm, err := validation.NormalizeDate(*ptr)
		if err != nil {
			return err
		}
		*ptr = norm
	}

	in.DOStatus = strings.ToUpper(strings.TrimSpace(in.DOStatus))
	if in.DOStatus == "" {
		if defaultPending {
			in.DOStatus = "PENDING"
		}
	} else if !allowedDOStatuses[in.DOStatus] {
		return fmt.Errorf("invalid doStatus %q (expected PENDING, HOLD_CHARGES, RELEASED, or NOT_REQUIRED)", in.DOStatus)
	}

	in.FreightLinerChargeStatus = strings.ToUpper(strings.TrimSpace(in.FreightLinerChargeStatus))
	if in.FreightLinerChargeStatus == "" {
		if defaultPending {
			in.FreightLinerChargeStatus = "PENDING"
		}
	} else if !allowedFreightLinerStatuses[in.FreightLinerChargeStatus] {
		return fmt.Errorf("invalid freightLinerChargeStatus %q (expected PENDING, PAID, or NOT_REQUIRED)", in.FreightLinerChargeStatus)
	}
	return nil
}

// EnsureActiveBOEAvailable verifies boeID exists in active boe_details and is not linked to another active shipment
// either directly via shipments.boe_id or via active boe_calculations.boe_id.
func EnsureActiveBOEAvailable(q RowQuerier, boeID, selfShipmentID string) error {
	var boeExists int
	if err := q.QueryRow(`SELECT COUNT(*) FROM boe_details WHERE id = ? AND deleted_at IS NULL`, boeID).Scan(&boeExists); err != nil {
		return err
	}
	if boeExists == 0 {
		return fmt.Errorf("active BOE %q not found", boeID)
	}

	var ownerID string
	err := q.QueryRow(`
		SELECT id FROM shipments
		WHERE boe_id = ? AND id <> ? AND deleted_at IS NULL
		LIMIT 1`, boeID, selfShipmentID).Scan(&ownerID)
	if err == nil && ownerID != "" {
		return fmt.Errorf("BOE %q is already linked to shipment %s", boeID, ownerID)
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}

	err = q.QueryRow(`
		SELECT shipment_id FROM boe_calculations
		WHERE boe_id = ? AND shipment_id <> ? AND deleted_at IS NULL
		LIMIT 1`, boeID, selfShipmentID).Scan(&ownerID)
	if err == nil && ownerID != "" {
		return fmt.Errorf("BOE %q is already linked to shipment %s via BOE calculation", boeID, ownerID)
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return nil
}
