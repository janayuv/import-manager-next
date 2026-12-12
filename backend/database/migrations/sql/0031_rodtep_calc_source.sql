-- Migration 0031: RoDTEP allocation ownership for BOE Duty Calculation scrip-part entries.
-- Allocations reserved by the BOE Duty Calculation Engine (SaveCalculation and linked BOE
-- workflow steps) are tagged BOE_CALCULATION and reconciled automatically; allocations made in
-- the RoDTEP Allocation Drawer stay MANUAL_DRAWER. Existing rows default to MANUAL_DRAWER.

ALTER TABLE rodtep_allocations ADD COLUMN source TEXT NOT NULL DEFAULT 'MANUAL_DRAWER'
    CHECK (source IN ('MANUAL_DRAWER', 'BOE_CALCULATION'));
ALTER TABLE rodtep_allocations ADD COLUMN calc_id TEXT;

CREATE INDEX IF NOT EXISTS idx_rodtep_alloc_boe_source ON rodtep_allocations(boe_id, source, scrip_id);
CREATE INDEX IF NOT EXISTS idx_rodtep_ledger_allocation ON rodtep_debit_ledger(allocation_id);

-- Ownership is immutable once an allocation exists.
CREATE TRIGGER IF NOT EXISTS trg_prevent_source_change_rodtep_allocations
BEFORE UPDATE OF source ON rodtep_allocations
FOR EACH ROW
WHEN OLD.source != NEW.source
BEGIN
    SELECT RAISE(ABORT, 'IMMUTABLE ALLOCATION: source cannot be changed');
END;
