// Package calcsync reconciles RoDTEP scrip allocations and the append-only debit ledger with the
// explicit scrip-part entries saved on a BOE Duty Calculation (boe_calculations.form_values_json →
// rodtepEntries).
//
// Every flow that changes a calculation's entries, its BOE link, or the BOE's finality (SaveCalculation,
// shipment wizard steps, BOE registry updates, calculation delete/restore, unlink) calls SyncBOETx inside
// its own transaction. SyncBOETx is idempotent: it reads the desired state (the active calculation linked
// to the BOE) and the current state (BOE_CALCULATION-owned allocations and ledger rows for that BOE) and
// applies only the difference: reserve, release, confirm, or append-only reversal.
package calcsync

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/janayuv/import-manager-next/backend/models"
)

// Allocation sources (rodtep_allocations.source, migration 0031).
const (
	SourceManualDrawer   = "MANUAL_DRAWER"
	SourceBOECalculation = "BOE_CALCULATION"
)

// Operator identifies who triggered a sync, for allocation, ledger and audit rows.
type Operator struct {
	UserID string
	Name   string
}

func (o Operator) normalized() Operator {
	if strings.TrimSpace(o.UserID) == "" {
		o.UserID = "SYSTEM"
	}
	if strings.TrimSpace(o.Name) == "" {
		o.Name = o.UserID
	}
	return o
}

// Querier is satisfied by *sql.DB and *sql.Tx.
type Querier interface {
	QueryRow(query string, args ...any) *sql.Row
	Query(query string, args ...any) (*sql.Rows, error)
}

// ToPaise converts INR to integer paise with half-away-from-zero rounding.
func ToPaise(inr float64) int64 {
	return int64(math.Round(inr * 100))
}

func inr(p int64) float64 { return float64(p) / 100.0 }

// Desired is the aggregated debit per scrip requested by a calculation.
type Desired struct {
	Paise      map[string]int64
	Order      []string
	PartsNote  map[string]string // scripID -> "Part A ₹x; Part B ₹y"
	ScripLabel map[string]string // scripID -> scrip number as entered
	Errors     []string          // rows with a debit but no master scrip
}

func (d Desired) total() int64 {
	var t int64
	for _, v := range d.Paise {
		t += v
	}
	return t
}

// AggregateEntries sums debit paise per ScripID (a scrip may debit several parts).
func AggregateEntries(entries []models.BOERoDTEPDebitEntry) Desired {
	d := Desired{Paise: map[string]int64{}, PartsNote: map[string]string{}, ScripLabel: map[string]string{}}
	notes := map[string][]string{}
	for _, e := range entries {
		p := ToPaise(e.DebitAmountINR)
		if p <= 0 {
			continue
		}
		id := strings.TrimSpace(e.ScripID)
		if id == "" {
			label := strings.TrimSpace(e.ScripNumber)
			if label == "" {
				label = "(blank)"
			}
			d.Errors = append(d.Errors, fmt.Sprintf(
				"Scrip %s on part %s is not selected from the RoDTEP Scrips master", label, strings.TrimSpace(e.PartNumber)))
			continue
		}
		if _, ok := d.Paise[id]; !ok {
			d.Order = append(d.Order, id)
		}
		d.Paise[id] += p
		if d.ScripLabel[id] == "" {
			d.ScripLabel[id] = strings.TrimSpace(e.ScripNumber)
		}
		notes[id] = append(notes[id], fmt.Sprintf("Part %s ₹%.2f", strings.TrimSpace(e.PartNumber), inr(p)))
	}
	sort.Strings(d.Order)
	for id, n := range notes {
		note := strings.Join(n, "; ")
		if len(note) > 480 {
			note = note[:477] + "..."
		}
		d.PartsNote[id] = note
	}
	return d
}

// heldState is what BOE_CALCULATION-owned rows already hold on a BOE, per scrip.
type heldState struct {
	pending   map[string]int64
	confirmed map[string]int64
}

func (h heldState) held(scripID string) int64 { return h.pending[scripID] + h.confirmed[scripID] }

func loadHeld(q Querier, boeID string) (heldState, error) {
	h := heldState{pending: map[string]int64{}, confirmed: map[string]int64{}}
	if strings.TrimSpace(boeID) == "" {
		return h, nil
	}
	rows, err := q.Query(`
		SELECT scrip_id, COALESCE(SUM(allocated_amount_paise - confirmed_amount_paise - released_amount_paise), 0)
		FROM rodtep_allocations
		WHERE boe_id = ? AND source = 'BOE_CALCULATION' AND status IN ('ALLOCATED', 'PARTIALLY_CONFIRMED')
		GROUP BY scrip_id`, boeID)
	if err != nil {
		return h, fmt.Errorf("load calculation allocations: %w", err)
	}
	for rows.Next() {
		var id string
		var v int64
		if err := rows.Scan(&id, &v); err != nil {
			rows.Close()
			return h, err
		}
		h.pending[id] = v
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return h, err
	}

	rows, err = q.Query(`
		SELECT l.scrip_id, COALESCE(SUM(CASE WHEN l.tx_type = 'DEBIT_CONFIRMED' THEN l.amount_paise ELSE -l.amount_paise END), 0)
		FROM rodtep_debit_ledger l
		WHERE l.boe_id = ? AND (
			l.allocation_id IN (SELECT a.id FROM rodtep_allocations a WHERE a.boe_id = ? AND a.source = 'BOE_CALCULATION')
			OR l.reversal_of_id IN (
				SELECT l2.id FROM rodtep_debit_ledger l2
				JOIN rodtep_allocations a2 ON a2.id = l2.allocation_id
				WHERE l2.boe_id = ? AND a2.source = 'BOE_CALCULATION'
			)
		)
		GROUP BY l.scrip_id`, boeID, boeID, boeID)
	if err != nil {
		return h, fmt.Errorf("load calculation debits: %w", err)
	}
	for rows.Next() {
		var id string
		var v int64
		if err := rows.Scan(&id, &v); err != nil {
			rows.Close()
			return h, err
		}
		h.confirmed[id] = v
	}
	rows.Close()
	return h, rows.Err()
}

// manualHold reports RoDTEP amounts held on a BOE through the manual allocation drawer.
func manualHold(q Querier, boeID string) (pending, confirmed int64, err error) {
	if err = q.QueryRow(`
		SELECT COALESCE(SUM(allocated_amount_paise - confirmed_amount_paise - released_amount_paise), 0)
		FROM rodtep_allocations
		WHERE boe_id = ? AND source != 'BOE_CALCULATION' AND status IN ('ALLOCATED', 'PARTIALLY_CONFIRMED')`, boeID,
	).Scan(&pending); err != nil {
		return 0, 0, fmt.Errorf("load manual allocations: %w", err)
	}
	var totalNet int64
	if err = q.QueryRow(`
		SELECT COALESCE(SUM(CASE WHEN tx_type = 'DEBIT_CONFIRMED' THEN amount_paise ELSE -amount_paise END), 0)
		FROM rodtep_debit_ledger WHERE boe_id = ?`, boeID,
	).Scan(&totalNet); err != nil {
		return 0, 0, fmt.Errorf("load BOE debits: %w", err)
	}
	h, err := loadHeld(q, boeID)
	if err != nil {
		return 0, 0, err
	}
	var calcNet int64
	for _, v := range h.confirmed {
		calcNet += v
	}
	return pending, totalNet - calcNet, nil
}

type scripRow struct {
	ID           string
	Number       string
	PortCode     string
	Status       string
	ExpiryDate   string
	ConfirmedBal int64
	Pending      int64
	Utilized     int64
	Recredit     int64
	Deleted      bool
}

func loadScrip(q Querier, scripID string) (scripRow, bool, error) {
	var r scripRow
	var deletedAt sql.NullString
	err := q.QueryRow(`
		SELECT id, scrip_number, scrip_port_code, status, expiry_date,
		       confirmed_balance_paise, pending_allocated_paise, confirmed_utilized_paise, reversal_recredit_paise, deleted_at
		FROM rodtep_scrips WHERE id = ?`, scripID,
	).Scan(&r.ID, &r.Number, &r.PortCode, &r.Status, &r.ExpiryDate,
		&r.ConfirmedBal, &r.Pending, &r.Utilized, &r.Recredit, &deletedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return r, false, nil
	}
	if err != nil {
		return r, false, fmt.Errorf("read scrip %s: %w", scripID, err)
	}
	r.Deleted = deletedAt.Valid && strings.TrimSpace(deletedAt.String) != ""
	return r, true, nil
}

func today() string { return time.Now().Format("2006-01-02") }

// referenceDate is the linked BOE date (so historical BOEs can use scrips valid on the filing date),
// or today for an unlinked calculation.
func referenceDate(q Querier, boeID string) (string, error) {
	if strings.TrimSpace(boeID) == "" {
		return today(), nil
	}
	var beDate string
	err := q.QueryRow(`SELECT COALESCE(be_date, '') FROM boe_details WHERE id = ?`, boeID).Scan(&beDate)
	if errors.Is(err, sql.ErrNoRows) {
		return today(), nil
	}
	if err != nil {
		return "", fmt.Errorf("read BOE date: %w", err)
	}
	beDate = strings.TrimSpace(beDate)
	if len(beDate) != 10 {
		return today(), nil
	}
	return beDate, nil
}

// CheckEntries validates entries against live scrip balances without writing anything.
// boeID may be empty (unlinked calculation). The edit-safe available balance adds back what
// BOE_CALCULATION rows already hold for this BOE, so re-saving the same debits never fails.
func CheckEntries(q Querier, boeID string, entries []models.BOERoDTEPDebitEntry) ([]models.BOERoDTEPScripCheck, []string, error) {
	return CheckEntriesWithHeld(q, boeID, boeID, entries)
}

// CheckEntriesWithHeld is CheckEntries where the balance this calculation already holds is read from
// heldBOEID (e.g. the BOE the calculation is being unlinked or switched from, whose holds are released
// in the same save), while expiry is judged against boeID's date (today when boeID is empty).
func CheckEntriesWithHeld(q Querier, boeID, heldBOEID string, entries []models.BOERoDTEPDebitEntry) ([]models.BOERoDTEPScripCheck, []string, error) {
	desired := AggregateEntries(entries)
	held, err := loadHeld(q, heldBOEID)
	if err != nil {
		return nil, nil, err
	}
	refDate, err := referenceDate(q, boeID)
	if err != nil {
		return nil, nil, err
	}
	return checkDesired(q, desired, held, refDate)
}

func checkDesired(q Querier, desired Desired, held heldState, refDate string) ([]models.BOERoDTEPScripCheck, []string, error) {
	checks := make([]models.BOERoDTEPScripCheck, 0, len(desired.Order))
	blocking := append([]string(nil), desired.Errors...)
	for _, id := range desired.Order {
		want := desired.Paise[id]
		sc, found, err := loadScrip(q, id)
		if err != nil {
			return nil, nil, err
		}
		chk := models.BOERoDTEPScripCheck{ScripID: id, ScripNumber: desired.ScripLabel[id], DebitedINR: inr(want)}
		if !found || sc.Deleted {
			chk.Blocking = true
			chk.Message = fmt.Sprintf("Scrip %s is not in the RoDTEP Scrips master", firstNonEmpty(chk.ScripNumber, id))
			checks = append(checks, chk)
			blocking = append(blocking, chk.Message)
			continue
		}
		h := held.held(id)
		avail := sc.ConfirmedBal - sc.Pending + h
		chk.ScripNumber = sc.Number
		chk.ScripPortCode = sc.PortCode
		chk.Status = sc.Status
		chk.ExpiryDate = sc.ExpiryDate
		chk.AvailableINR = inr(avail)
		chk.HeldByThisBOEINR = inr(h)

		switch {
		case want > avail:
			chk.Message = fmt.Sprintf("Scrip %s debit (₹%.2f) exceeds available balance (₹%.2f)", sc.Number, inr(want), inr(avail))
		case want > h && sc.Status == models.ScripStatusSuspended:
			chk.Message = fmt.Sprintf("Scrip %s is SUSPENDED and cannot be debited", sc.Number)
		case want > h && sc.ExpiryDate < refDate:
			chk.Message = fmt.Sprintf("Scrip %s expired on %s (before %s)", sc.Number, sc.ExpiryDate, refDate)
		}
		if chk.Message != "" {
			chk.Blocking = true
			blocking = append(blocking, chk.Message)
		}
		checks = append(checks, chk)
	}
	return checks, blocking, nil
}

// boeRow is the linked boe_details state that decides reservation vs confirmation.
type boeRow struct {
	ID          string
	Number      string
	Date        string
	Location    string
	Stage       string
	OOCDate     string
	Challan     string
	PaymentDate string
	DutyPaid    float64
	Deleted     bool
}

func loadBOE(q Querier, boeID string) (boeRow, bool, error) {
	var b boeRow
	var deletedAt sql.NullString
	err := q.QueryRow(`
		SELECT id, COALESCE(be_number, ''), COALESCE(be_date, ''), COALESCE(location, ''),
		       COALESCE(boe_stage, ''), COALESCE(ooc_date, ''), COALESCE(challan_number, ''),
		       COALESCE(payment_date, ''), COALESCE(duty_paid, 0), deleted_at
		FROM boe_details WHERE id = ?`, boeID,
	).Scan(&b.ID, &b.Number, &b.Date, &b.Location, &b.Stage, &b.OOCDate, &b.Challan, &b.PaymentDate, &b.DutyPaid, &deletedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return b, false, nil
	}
	if err != nil {
		return b, false, fmt.Errorf("read BOE %s: %w", boeID, err)
	}
	b.Deleted = deletedAt.Valid && strings.TrimSpace(deletedAt.String) != ""
	return b, true, nil
}

type calcRow struct {
	ID      string
	Status  string
	Entries []models.BOERoDTEPDebitEntry
}

func loadActiveCalc(q Querier, boeID string) (calcRow, bool, error) {
	var c calcRow
	var formJSON string
	err := q.QueryRow(`
		SELECT id, COALESCE(status, ''), COALESCE(form_values_json, '')
		FROM boe_calculations
		WHERE boe_id = ? AND deleted_at IS NULL
		ORDER BY created_at DESC, id DESC LIMIT 1`, boeID,
	).Scan(&c.ID, &c.Status, &formJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return c, false, nil
	}
	if err != nil {
		return c, false, fmt.Errorf("read linked calculation: %w", err)
	}
	var params struct {
		RoDTEPEntries []models.BOERoDTEPDebitEntry `json:"rodtepEntries"`
	}
	if strings.TrimSpace(formJSON) != "" {
		if err := json.Unmarshal([]byte(formJSON), &params); err != nil {
			return c, false, fmt.Errorf("parse calculation %s: %w", c.ID, err)
		}
	}
	c.Entries = params.RoDTEPEntries
	return c, true, nil
}

// IsCalculationManaged reports whether RoDTEP debits on boeID are owned by the BOE Duty Calculation
// Engine: the linked calculation carries scrip entries, or calculation-owned rows still hold balance.
func IsCalculationManaged(q Querier, boeID string) (bool, string, error) {
	boeID = strings.TrimSpace(boeID)
	if boeID == "" {
		return false, "", nil
	}
	calc, ok, err := loadActiveCalc(q, boeID)
	if err != nil {
		return false, "", err
	}
	if ok && AggregateEntries(calc.Entries).total() > 0 {
		return true, calc.ID, nil
	}
	held, err := loadHeld(q, boeID)
	if err != nil {
		return false, "", err
	}
	for id := range held.pending {
		if held.held(id) > 0 {
			return true, calc.ID, nil
		}
	}
	for id := range held.confirmed {
		if held.held(id) > 0 {
			return true, calc.ID, nil
		}
	}
	return false, calc.ID, nil
}

// SyncBOETx reconciles BOE_CALCULATION allocations and ledger rows for boeID with the active
// calculation linked to it. A BOE with no linked calculation (unlinked, deleted, switched) or a
// deleted BOE has a desired state of zero, so its calculation-owned holds are released and its
// confirmed debits are reversed (append-only). Safe to call repeatedly.
func SyncBOETx(tx *sql.Tx, boeID string, op Operator, reason string) error {
	boeID = strings.TrimSpace(boeID)
	if boeID == "" {
		return nil
	}
	op = op.normalized()

	boe, found, err := loadBOE(tx, boeID)
	if err != nil {
		return err
	}
	if !found {
		return nil // no BOE row => FK guarantees no allocations or ledger rows exist
	}

	desired := Desired{Paise: map[string]int64{}, PartsNote: map[string]string{}, ScripLabel: map[string]string{}}
	calc, hasCalc, err := loadActiveCalc(tx, boeID)
	if err != nil {
		return err
	}
	if hasCalc && !boe.Deleted {
		desired = AggregateEntries(calc.Entries)
	}

	held, err := loadHeld(tx, boeID)
	if err != nil {
		return err
	}

	scripSet := map[string]bool{}
	for id := range desired.Paise {
		scripSet[id] = true
	}
	for id, v := range held.pending {
		if v != 0 {
			scripSet[id] = true
		}
	}
	for id, v := range held.confirmed {
		if v != 0 {
			scripSet[id] = true
		}
	}
	if len(scripSet) == 0 && len(desired.Errors) == 0 {
		return nil
	}

	if desired.total() > 0 || len(desired.Errors) > 0 {
		mPending, mConfirmed, mErr := manualHold(tx, boeID)
		if mErr != nil {
			return mErr
		}
		if mPending > 0 || mConfirmed > 0 {
			return fmt.Errorf(
				"BOE %s already has RoDTEP debits recorded in the RoDTEP Allocation Drawer (reserved ₹%.2f, confirmed ₹%.2f); close or reverse them there before entering scrip debits in the BOE calculation",
				boe.Number, inr(mPending), inr(mConfirmed))
		}
		refDate := boe.Date
		if len(strings.TrimSpace(refDate)) != 10 {
			refDate = today()
		}
		_, blocking, cErr := checkDesired(tx, desired, held, refDate)
		if cErr != nil {
			return cErr
		}
		if len(blocking) > 0 {
			return fmt.Errorf("RoDTEP scrip validation failed: %s", strings.Join(blocking, "; "))
		}
	}

	finalize := strings.TrimSpace(boe.Number) != "" && !boe.Deleted && (strings.EqualFold(boe.Stage, "FINAL_COPY") ||
		strings.TrimSpace(boe.OOCDate) != "" || strings.TrimSpace(boe.Challan) != "" || boe.DutyPaid > 0 ||
		(hasCalc && calc.Status == "Reconciled"))

	ids := make([]string, 0, len(scripSet))
	for id := range scripSet {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	w := writer{tx: tx, boe: boe, calcID: calc.ID, op: op, reason: strings.TrimSpace(reason)}
	for _, id := range ids {
		if err := w.syncScrip(id, desired.Paise[id], held.confirmed[id], finalize, desired.PartsNote[id]); err != nil {
			return err
		}
	}
	return nil
}

type writer struct {
	tx     *sql.Tx
	boe    boeRow
	calcID string
	op     Operator
	reason string
}

type openAlloc struct {
	ID        string
	Allocated int64
	Confirmed int64
	Released  int64
	Status    string
}

func (a openAlloc) outstanding() int64 { return a.Allocated - a.Confirmed - a.Released }

func (w writer) openAllocations(scripID string) ([]openAlloc, error) {
	rows, err := w.tx.Query(`
		SELECT id, allocated_amount_paise, confirmed_amount_paise, released_amount_paise, status
		FROM rodtep_allocations
		WHERE boe_id = ? AND scrip_id = ? AND source = 'BOE_CALCULATION' AND status IN ('ALLOCATED', 'PARTIALLY_CONFIRMED')
		ORDER BY created_at ASC, rowid ASC`, w.boe.ID, scripID)
	if err != nil {
		return nil, fmt.Errorf("list open allocations: %w", err)
	}
	defer rows.Close()
	var out []openAlloc
	for rows.Next() {
		var a openAlloc
		if err := rows.Scan(&a.ID, &a.Allocated, &a.Confirmed, &a.Released, &a.Status); err != nil {
			return nil, err
		}
		if a.outstanding() > 0 {
			out = append(out, a)
		}
	}
	return out, rows.Err()
}

type confirmedDebit struct {
	ID           string
	AllocationID string
	Remaining    int64
}

func (w writer) reversibleDebits(scripID string) ([]confirmedDebit, error) {
	rows, err := w.tx.Query(`
		SELECT l.id, COALESCE(l.allocation_id, ''),
		       l.amount_paise - COALESCE((SELECT SUM(r.amount_paise) FROM rodtep_debit_ledger r WHERE r.reversal_of_id = l.id), 0)
		FROM rodtep_debit_ledger l
		JOIN rodtep_allocations a ON a.id = l.allocation_id
		WHERE l.boe_id = ? AND l.scrip_id = ? AND l.tx_type = 'DEBIT_CONFIRMED' AND a.source = 'BOE_CALCULATION'
		ORDER BY l.created_at DESC, l.rowid DESC`, w.boe.ID, scripID)
	if err != nil {
		return nil, fmt.Errorf("list confirmed debits: %w", err)
	}
	defer rows.Close()
	var out []confirmedDebit
	for rows.Next() {
		var d confirmedDebit
		if err := rows.Scan(&d.ID, &d.AllocationID, &d.Remaining); err != nil {
			return nil, err
		}
		if d.Remaining > 0 {
			out = append(out, d)
		}
	}
	return out, rows.Err()
}

func (w writer) syncScrip(scripID string, desired, confirmedNet int64, finalize bool, partsNote string) error {
	open, err := w.openAllocations(scripID)
	if err != nil {
		return err
	}
	var pending int64
	for _, a := range open {
		pending += a.outstanding()
	}

	if desired < confirmedNet {
		// Reduced/removed below what was already confirmed: release every open hold, then
		// re-credit the excess through append-only reversals (newest debits first).
		for i := len(open) - 1; i >= 0; i-- {
			if err := w.release(scripID, open[i], open[i].outstanding()); err != nil {
				return err
			}
		}
		excess := confirmedNet - desired
		debits, err := w.reversibleDebits(scripID)
		if err != nil {
			return err
		}
		for _, d := range debits {
			if excess <= 0 {
				break
			}
			amt := d.Remaining
			if amt > excess {
				amt = excess
			}
			if err := w.reverse(scripID, d, amt); err != nil {
				return err
			}
			excess -= amt
		}
		if excess > 0 {
			return fmt.Errorf("cannot reverse ₹%.2f on scrip %s: no calculation-owned debits left to reverse", inr(excess), scripID)
		}
		return w.refreshScripStatus(scripID)
	}

	need := desired - confirmedNet
	if pending > need {
		surplus := pending - need
		for i := len(open) - 1; i >= 0 && surplus > 0; i-- {
			amt := open[i].outstanding()
			if amt > surplus {
				amt = surplus
			}
			if err := w.release(scripID, open[i], amt); err != nil {
				return err
			}
			open[i].Released += amt
			surplus -= amt
		}
	} else if pending < need {
		a, err := w.reserve(scripID, need-pending, partsNote)
		if err != nil {
			return err
		}
		open = append(open, a)
	}

	if finalize && need > 0 {
		toConfirm := need
		for i := range open {
			if toConfirm <= 0 {
				break
			}
			amt := open[i].outstanding()
			if amt <= 0 {
				continue
			}
			if amt > toConfirm {
				amt = toConfirm
			}
			if err := w.confirm(scripID, open[i], amt); err != nil {
				return err
			}
			open[i].Confirmed += amt
			toConfirm -= amt
		}
	}
	return w.refreshScripStatus(scripID)
}

func nowTS() string { return time.Now().Format("2006-01-02 15:04:05") }

func shortID() string { return strings.ToUpper(uuid.NewString()[:8]) }

func (w writer) audit(event, scripID, allocID, ledgerID string, amount int64, reason string) error {
	_, err := w.tx.Exec(`
		INSERT INTO rodtep_audit_logs (
			id, event_type, scrip_id, allocation_id, ledger_id, boe_id, amount_paise, reason, performed_by, performed_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		uuid.NewString(), event, scripID, nullIfEmpty(allocID), nullIfEmpty(ledgerID), w.boe.ID, amount, reason, w.op.Name, nowTS(),
	)
	if err != nil {
		return fmt.Errorf("record RoDTEP audit: %w", err)
	}
	return nil
}

func (w writer) why(action string) string {
	base := fmt.Sprintf("%s via BOE calculation %s for BOE %s", action, firstNonEmpty(w.calcID, "(none)"), w.boe.Number)
	if w.reason != "" {
		base += " — " + w.reason
	}
	return base
}

func (w writer) reserve(scripID string, amount int64, partsNote string) (openAlloc, error) {
	sc, found, err := loadScrip(w.tx, scripID)
	if err != nil {
		return openAlloc{}, err
	}
	if !found || sc.Deleted {
		return openAlloc{}, fmt.Errorf("scrip %s not found in RoDTEP Scrips master", scripID)
	}
	if amount > sc.ConfirmedBal-sc.Pending {
		return openAlloc{}, fmt.Errorf("scrip %s: reservation ₹%.2f exceeds available balance ₹%.2f", sc.Number, inr(amount), inr(sc.ConfirmedBal-sc.Pending))
	}
	now := nowTS()
	allocID := uuid.NewString()
	allocRef := fmt.Sprintf("ALC-%s-%s", time.Now().Format("20060102"), shortID())
	remarks := "BOE calculation " + firstNonEmpty(w.calcID, "")
	if partsNote != "" {
		remarks += ": " + partsNote
	}
	if _, err := w.tx.Exec(`
		INSERT INTO rodtep_allocations (
			id, allocation_ref, scrip_id, boe_id, boe_number, boe_date, boe_port_code,
			allocated_amount_paise, confirmed_amount_paise, released_amount_paise,
			status, operator_user_id, operator_name, remarks, source, calc_id, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, 0, 'ALLOCATED', ?, ?, ?, 'BOE_CALCULATION', ?, ?, ?)`,
		allocID, allocRef, scripID, w.boe.ID, w.boe.Number, w.boe.Date, w.boe.Location,
		amount, w.op.UserID, w.op.Name, remarks, nullIfEmpty(w.calcID), now, now,
	); err != nil {
		return openAlloc{}, fmt.Errorf("reserve scrip %s: %w", sc.Number, err)
	}
	if _, err := w.tx.Exec(`UPDATE rodtep_scrips SET pending_allocated_paise = pending_allocated_paise + ?, updated_at = ? WHERE id = ?`,
		amount, now, scripID); err != nil {
		return openAlloc{}, fmt.Errorf("reserve scrip balance %s: %w", sc.Number, err)
	}
	if err := w.audit(models.AuditEventAllocationReserved, scripID, allocID, "", amount,
		w.why(fmt.Sprintf("Reserved ₹%.2f on scrip %s", inr(amount), sc.Number))); err != nil {
		return openAlloc{}, err
	}
	return openAlloc{ID: allocID, Allocated: amount, Status: models.AllocStatusAllocated}, nil
}

func (w writer) release(scripID string, a openAlloc, amount int64) error {
	if amount <= 0 {
		return nil
	}
	newReleased := a.Released + amount
	status := a.Status
	if a.Allocated-a.Confirmed-newReleased <= 0 {
		if a.Confirmed == 0 {
			status = models.AllocStatusCancelled
		} else {
			status = models.AllocStatusClosed
		}
	}
	now := nowTS()
	if _, err := w.tx.Exec(`UPDATE rodtep_allocations SET released_amount_paise = ?, status = ?, updated_at = ? WHERE id = ?`,
		newReleased, status, now, a.ID); err != nil {
		return fmt.Errorf("release allocation %s: %w", a.ID, err)
	}
	if _, err := w.tx.Exec(`UPDATE rodtep_scrips SET pending_allocated_paise = MAX(pending_allocated_paise - ?, 0), updated_at = ? WHERE id = ?`,
		amount, now, scripID); err != nil {
		return fmt.Errorf("release scrip reservation: %w", err)
	}
	return w.audit(models.AuditEventAllocationReleased, scripID, a.ID, "", amount,
		w.why(fmt.Sprintf("Released ₹%.2f reserved", inr(amount))))
}

func (w writer) debitDate() string {
	for _, d := range []string{w.boe.PaymentDate, w.boe.OOCDate, w.boe.Date} {
		if d = strings.TrimSpace(d); len(d) >= 10 {
			return d[:10]
		}
	}
	return today()
}

func (w writer) confirm(scripID string, a openAlloc, amount int64) error {
	sc, found, err := loadScrip(w.tx, scripID)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("scrip %s not found", scripID)
	}
	if amount > sc.ConfirmedBal {
		return fmt.Errorf("scrip %s: confirmed debit ₹%.2f exceeds confirmed balance ₹%.2f", sc.Number, inr(amount), inr(sc.ConfirmedBal))
	}
	newBal := sc.ConfirmedBal - amount
	newPending := sc.Pending - amount
	if newPending < 0 {
		newPending = 0
	}
	now := nowTS()
	if _, err := w.tx.Exec(`
		UPDATE rodtep_scrips
		SET confirmed_utilized_paise = ?, confirmed_balance_paise = ?, pending_allocated_paise = ?, updated_at = ?
		WHERE id = ?`, sc.Utilized+amount, newBal, newPending, now, scripID); err != nil {
		return fmt.Errorf("debit scrip %s: %w", sc.Number, err)
	}
	newConfirmed := a.Confirmed + amount
	status := models.AllocStatusPartiallyConfirmed
	if newConfirmed+a.Released >= a.Allocated {
		status = models.AllocStatusConfirmed
	}
	if _, err := w.tx.Exec(`UPDATE rodtep_allocations SET confirmed_amount_paise = ?, status = ?, updated_at = ? WHERE id = ?`,
		newConfirmed, status, now, a.ID); err != nil {
		return fmt.Errorf("confirm allocation %s: %w", a.ID, err)
	}
	ledgerID := uuid.NewString()
	if _, err := w.tx.Exec(`
		INSERT INTO rodtep_debit_ledger (
			id, transaction_ref, allocation_id, scrip_id, scrip_number, scrip_port_code,
			boe_id, boe_number, boe_date, boe_port_code,
			tx_type, amount_paise, previous_confirmed_balance_paise, remaining_confirmed_balance_paise,
			icegate_transaction_ref, challan_number, debit_date,
			operator_user_id, operator_name, supporting_doc_ref, remarks, reversal_of_id, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'DEBIT_CONFIRMED', ?, ?, ?, NULL, ?, ?, ?, ?, ?, ?, NULL, ?)`,
		ledgerID, fmt.Sprintf("TX-%s-%s", time.Now().Format("20060102"), shortID()), a.ID, scripID, sc.Number, sc.PortCode,
		w.boe.ID, w.boe.Number, w.boe.Date, w.boe.Location,
		amount, sc.ConfirmedBal, newBal,
		nullIfEmpty(w.boe.Challan), w.debitDate(),
		w.op.UserID, w.op.Name, "BOE-"+w.boe.Number, w.why("Auto-confirmed"), now,
	); err != nil {
		return fmt.Errorf("confirm debit on scrip %s: %w", sc.Number, err)
	}
	return w.audit(models.AuditEventDebitConfirmed, scripID, a.ID, ledgerID, amount,
		w.why(fmt.Sprintf("Confirmed debit of ₹%.2f on scrip %s", inr(amount), sc.Number)))
}

func (w writer) reverse(scripID string, d confirmedDebit, amount int64) error {
	sc, found, err := loadScrip(w.tx, scripID)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("scrip %s not found", scripID)
	}
	newBal := sc.ConfirmedBal + amount
	now := nowTS()
	if _, err := w.tx.Exec(`
		UPDATE rodtep_scrips SET reversal_recredit_paise = ?, confirmed_balance_paise = ?, updated_at = ? WHERE id = ?`,
		sc.Recredit+amount, newBal, now, scripID); err != nil {
		return fmt.Errorf("re-credit scrip %s: %w", sc.Number, err)
	}
	revID := uuid.NewString()
	if _, err := w.tx.Exec(`
		INSERT INTO rodtep_debit_ledger (
			id, transaction_ref, allocation_id, scrip_id, scrip_number, scrip_port_code,
			boe_id, boe_number, boe_date, boe_port_code,
			tx_type, amount_paise, previous_confirmed_balance_paise, remaining_confirmed_balance_paise,
			icegate_transaction_ref, challan_number, debit_date,
			operator_user_id, operator_name, supporting_doc_ref, remarks, reversal_of_id, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'DEBIT_REVERSAL', ?, ?, ?, NULL, NULL, ?, ?, ?, ?, ?, ?, ?)`,
		revID, fmt.Sprintf("REV-%s-%s", time.Now().Format("20060102"), shortID()), nullIfEmpty(d.AllocationID), scripID, sc.Number, sc.PortCode,
		w.boe.ID, w.boe.Number, w.boe.Date, w.boe.Location,
		amount, sc.ConfirmedBal, newBal,
		today(), w.op.UserID, w.op.Name, "BOE-"+w.boe.Number, w.why("Auto-reversed"), d.ID, now,
	); err != nil {
		return fmt.Errorf("reverse debit on scrip %s: %w", sc.Number, err)
	}
	return w.audit(models.AuditEventDebitReversed, scripID, d.AllocationID, revID, amount,
		w.why(fmt.Sprintf("Reversed ₹%.2f on scrip %s", inr(amount), sc.Number)))
}

func (w writer) refreshScripStatus(scripID string) error {
	sc, found, err := loadScrip(w.tx, scripID)
	if err != nil || !found {
		return err
	}
	status := sc.Status
	switch {
	case sc.Status == models.ScripStatusSuspended:
	case sc.ConfirmedBal == 0:
		status = models.ScripStatusExhausted
	case sc.ExpiryDate < today():
		status = models.ScripStatusExpired
	default:
		status = models.ScripStatusActive
	}
	if status == sc.Status {
		return nil
	}
	if _, err := w.tx.Exec(`UPDATE rodtep_scrips SET status = ?, updated_at = ? WHERE id = ?`, status, nowTS(), scripID); err != nil {
		return fmt.Errorf("update scrip status: %w", err)
	}
	return nil
}

func nullIfEmpty(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
