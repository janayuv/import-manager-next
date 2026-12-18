-- Migration 0034: Tally Prime Expense Invoice Entry (Settings, Service Provider & Expense Type Mappings, Expense Voucher Push Logs)

ALTER TABLE tally_settings ADD COLUMN expense_voucher_type TEXT NOT NULL DEFAULT 'Expenses Journal';
ALTER TABLE tally_settings ADD COLUMN expense_cgst_ledger TEXT NOT NULL DEFAULT 'CGST Receivable';
ALTER TABLE tally_settings ADD COLUMN expense_sgst_ledger TEXT NOT NULL DEFAULT 'SGST Receivable';
ALTER TABLE tally_settings ADD COLUMN expense_igst_ledger TEXT NOT NULL DEFAULT 'IGST Receivable';
ALTER TABLE tally_settings ADD COLUMN expense_tds_ledger TEXT NOT NULL DEFAULT 'TDS - Contract';
ALTER TABLE tally_settings ADD COLUMN expense_round_off_ledger TEXT NOT NULL DEFAULT 'Round Off';
ALTER TABLE tally_settings ADD COLUMN expense_default_voucher_date TEXT NOT NULL DEFAULT 'TODAY' CHECK (expense_default_voucher_date IN ('TODAY','VENDOR_INVOICE','CHA_INVOICE'));
ALTER TABLE tally_settings ADD COLUMN expense_line_ref_source TEXT NOT NULL DEFAULT 'AUTO' CHECK (expense_line_ref_source IN ('AUTO','SHIPMENT_INVOICE','VENDOR_INVOICE'));
ALTER TABLE tally_settings ADD COLUMN expense_narration_template TEXT NOT NULL DEFAULT '{ExpenseLabel} for {Supplier} INVOICE NO {ShipInvRef}[ BOE No {BOERef}][ and TDS deducted @ {TDSRate}% on Rs {BaseINR} Rs {TDSINR}]';
ALTER TABLE tally_settings ADD COLUMN expense_go_live_date TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS tally_service_provider_mappings (
    id TEXT PRIMARY KEY,
    service_provider_id TEXT NOT NULL UNIQUE REFERENCES service_providers(id),
    tally_ledger_name TEXT NOT NULL COLLATE NOCASE,
    line_ref_source TEXT NOT NULL DEFAULT 'INHERIT' CHECK (line_ref_source IN ('INHERIT','SHIPMENT_INVOICE','VENDOR_INVOICE')),
    tds_ledger TEXT NOT NULL DEFAULT '' COLLATE NOCASE,
    narration_template TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL,
    updated_by TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS tally_expense_type_mappings (
    id TEXT PRIMARY KEY,
    expense_type_id TEXT NOT NULL REFERENCES expense_types(id),
    shipment_mode TEXT NOT NULL DEFAULT '' COLLATE NOCASE,
    tally_expense_ledger TEXT NOT NULL COLLATE NOCASE,
    narration_label TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL,
    updated_by TEXT NOT NULL,
    UNIQUE (expense_type_id, shipment_mode)
);

CREATE TABLE IF NOT EXISTS tally_expense_logs (
    id TEXT PRIMARY KEY,
    expense_invoice_id TEXT NOT NULL REFERENCES expense_invoices(id),
    shipment_id TEXT NOT NULL DEFAULT '',
    clearing_agent_id TEXT NOT NULL DEFAULT '',
    entry_kind TEXT NOT NULL CHECK (entry_kind IN ('EXPENSE_BILL', 'EXPENSE_CHA_REIMB')),
    voucher_type TEXT NOT NULL,
    voucher_date TEXT NOT NULL,
    total_amount_inr INTEGER NOT NULL,
    primary_ref_no TEXT NOT NULL,
    vendor_ref_no TEXT NOT NULL,
    cha_ref_no TEXT NOT NULL DEFAULT '',
    cha_ref_type_used TEXT NOT NULL DEFAULT '',
    party_ledger_name TEXT NOT NULL DEFAULT '',
    narration TEXT NOT NULL,
    remote_id TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('PUSHING','PUSHED','UNKNOWN','INCIDENT','FAILED','XML_EXPORTED','RESET','MANUAL_DONE')),
    tally_master_id TEXT NOT NULL DEFAULT '',
    tally_voucher_number TEXT NOT NULL DEFAULT '',
    tally_company_guid TEXT NOT NULL DEFAULT '',
    altered_count INTEGER NOT NULL DEFAULT 0,
    source_hash TEXT NOT NULL DEFAULT '',
    source_snapshot_json TEXT NOT NULL DEFAULT '',
    request_xml TEXT NOT NULL,
    response_xml TEXT NOT NULL DEFAULT '',
    error_message TEXT NOT NULL DEFAULT '',
    pushed_by TEXT NOT NULL,
    pushed_at TEXT NOT NULL,
    reset_reason TEXT NOT NULL DEFAULT '',
    reset_by TEXT NOT NULL DEFAULT '',
    reset_at TEXT NOT NULL DEFAULT ''
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_tally_expense_active_push
    ON tally_expense_logs(expense_invoice_id, entry_kind)
    WHERE status IN ('PUSHING','PUSHED','UNKNOWN','INCIDENT','MANUAL_DONE');

CREATE INDEX IF NOT EXISTS idx_tally_expense_logs_inv
    ON tally_expense_logs(expense_invoice_id, entry_kind, pushed_at);

CREATE INDEX IF NOT EXISTS idx_tally_expense_logs_cha
    ON tally_expense_logs(clearing_agent_id, cha_ref_no);
