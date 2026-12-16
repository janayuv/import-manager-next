-- Migration 0032: Tally Prime Integration (Settings, Master Caches, Name Mappings & Voucher Push Logs)

CREATE TABLE IF NOT EXISTS tally_settings (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    server_url TEXT NOT NULL DEFAULT 'http://localhost:9000',
    tally_company_name TEXT NOT NULL DEFAULT '',
    tally_company_guid TEXT NOT NULL DEFAULT '',
    tally_lock_date TEXT NOT NULL DEFAULT '',
    invoice_voucher_type TEXT NOT NULL DEFAULT 'Purchase',
    boe_voucher_type TEXT NOT NULL DEFAULT 'Import Purchases',
    default_purchase_ledger TEXT NOT NULL DEFAULT 'Raw Materials - Imported',
    igst_ledger TEXT NOT NULL DEFAULT 'IGST Receivable (IMPORT)',
    customs_duty_ledger TEXT NOT NULL DEFAULT 'Customs Duty Paid(Raw Matl)',
    customs_advance_ledger TEXT NOT NULL DEFAULT 'Customs Duty Advance',
    boe_ref_prefix TEXT NOT NULL DEFAULT '',
    invoice_supplier_ref_type TEXT NOT NULL DEFAULT 'New Ref' CHECK (invoice_supplier_ref_type IN ('New Ref','Agst Ref')),
    boe_advance_ref_type TEXT NOT NULL DEFAULT 'New Ref' CHECK (boe_advance_ref_type IN ('New Ref','Agst Ref')),
    read_timeout_sec INTEGER NOT NULL DEFAULT 10,
    write_timeout_sec INTEGER NOT NULL DEFAULT 15,
    live_push_enabled INTEGER NOT NULL DEFAULT 0,
    last_synced_at TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL DEFAULT '',
    updated_by TEXT NOT NULL DEFAULT ''
);

INSERT OR IGNORE INTO tally_settings (id) VALUES (1);

CREATE TABLE IF NOT EXISTS tally_ledger_cache (
    name TEXT PRIMARY KEY COLLATE NOCASE,
    parent_group TEXT NOT NULL DEFAULT '',
    is_billwise_on INTEGER NOT NULL DEFAULT 0,
    synced_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS tally_voucher_type_cache (
    name TEXT PRIMARY KEY COLLATE NOCASE,
    parent_type TEXT NOT NULL DEFAULT '',
    numbering_method TEXT NOT NULL DEFAULT '',
    synced_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS tally_supplier_mappings (
    id TEXT PRIMARY KEY,
    supplier_id TEXT NOT NULL UNIQUE REFERENCES suppliers(id),
    tally_ledger_name TEXT NOT NULL COLLATE NOCASE,
    updated_at TEXT NOT NULL,
    updated_by TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS tally_category_mappings (
    id TEXT PRIMARY KEY,
    goods_category TEXT NOT NULL UNIQUE COLLATE NOCASE,
    tally_purchase_ledger TEXT NOT NULL COLLATE NOCASE,
    updated_at TEXT NOT NULL,
    updated_by TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS tally_voucher_logs (
    id TEXT PRIMARY KEY,
    shipment_id TEXT NOT NULL REFERENCES shipments(id),
    boe_id TEXT NOT NULL DEFAULT '',
    boe_calc_id TEXT NOT NULL DEFAULT '',
    entry_kind TEXT NOT NULL CHECK (entry_kind IN ('INVOICE', 'BOE')),
    voucher_type TEXT NOT NULL,
    voucher_date TEXT NOT NULL,
    total_amount_inr INTEGER NOT NULL,
    primary_ref_no TEXT NOT NULL,
    boe_ref_no TEXT NOT NULL DEFAULT '',
    ref_type TEXT NOT NULL DEFAULT '',
    narration TEXT NOT NULL,
    remote_id TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('PUSHING','PUSHED','UNKNOWN','INCIDENT','FAILED','XML_EXPORTED','RESET')),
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

CREATE UNIQUE INDEX IF NOT EXISTS idx_tally_active_push
    ON tally_voucher_logs(shipment_id, entry_kind)
    WHERE status IN ('PUSHING','PUSHED','UNKNOWN','INCIDENT');

CREATE INDEX IF NOT EXISTS idx_tally_logs_shipment
    ON tally_voucher_logs(shipment_id, entry_kind, pushed_at);
