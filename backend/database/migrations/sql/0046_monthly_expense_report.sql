-- Migration 0046: Monthly Expense Report ledger mappings, optional period metadata (sales/remarks), and optional export clearance entries

CREATE TABLE IF NOT EXISTS monthly_expense_ledger_mappings (
    expense_type_id TEXT PRIMARY KEY REFERENCES expense_types(id),
    ledger_key TEXT NOT NULL CHECK (ledger_key IN (
        'AIR_FREIGHT',
        'SEA_FREIGHT',
        'CLEARING',
        'LINER',
        'CFS',
        'WAREHOUSE',
        'TRANSPORTATION',
        'EXPORT_CLEARANCE',
        'OTHER'
    )),
    updated_at TEXT NOT NULL,
    updated_by TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_melm_ledger_key
    ON monthly_expense_ledger_mappings(ledger_key);

CREATE TABLE IF NOT EXISTS monthly_expense_period_meta (
    year INTEGER NOT NULL,
    month INTEGER NOT NULL CHECK (month BETWEEN 1 AND 12),
    sales_paise INTEGER NOT NULL DEFAULT 0,
    remarks_json TEXT NOT NULL DEFAULT '{}',
    updated_at TEXT NOT NULL,
    updated_by TEXT NOT NULL,
    PRIMARY KEY (year, month)
);

CREATE TABLE IF NOT EXISTS monthly_expense_export_entries (
    id TEXT PRIMARY KEY,
    year INTEGER NOT NULL,
    month INTEGER NOT NULL CHECK (month BETWEEN 1 AND 12),
    supplier_name TEXT NOT NULL DEFAULT '',
    invoice_no TEXT NOT NULL DEFAULT '',
    material TEXT NOT NULL DEFAULT '',
    forwarder_name TEXT NOT NULL DEFAULT '',
    amount_paise INTEGER NOT NULL DEFAULT 0,
    remarks TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    updated_by TEXT NOT NULL,
    deleted_at TEXT,
    deleted_by TEXT
);

CREATE INDEX IF NOT EXISTS idx_meee_period_active
    ON monthly_expense_export_entries(year, month)
    WHERE deleted_at IS NULL;

-- Delete protection trigger mirroring 0013 / 0035
CREATE TRIGGER IF NOT EXISTS trg_prevent_delete_expense_type_with_ledger_mapping
BEFORE DELETE ON expense_types
FOR EACH ROW
WHEN (SELECT COUNT(*) FROM monthly_expense_ledger_mappings WHERE expense_type_id = OLD.id) > 0
BEGIN
    SELECT RAISE(ABORT, 'FOREIGN KEY RESTRICTION: cannot delete expense type while referencing monthly expense ledger mappings exist');
END;
