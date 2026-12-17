-- Migration 0033: Tally MANUAL_DONE status and delivery gate setting

CREATE TABLE tally_voucher_logs_new (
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

INSERT INTO tally_voucher_logs_new (
    id, shipment_id, boe_id, boe_calc_id, entry_kind, voucher_type, voucher_date, total_amount_inr,
    primary_ref_no, boe_ref_no, ref_type, narration, remote_id, status,
    tally_master_id, tally_voucher_number, tally_company_guid, altered_count,
    source_hash, source_snapshot_json, request_xml, response_xml, error_message,
    pushed_by, pushed_at, reset_reason, reset_by, reset_at
)
SELECT
    id, shipment_id, boe_id, boe_calc_id, entry_kind, voucher_type, voucher_date, total_amount_inr,
    primary_ref_no, boe_ref_no, ref_type, narration, remote_id, status,
    tally_master_id, tally_voucher_number, tally_company_guid, altered_count,
    source_hash, source_snapshot_json, request_xml, response_xml, error_message,
    pushed_by, pushed_at, reset_reason, reset_by, reset_at
FROM tally_voucher_logs;

DROP TABLE tally_voucher_logs;

ALTER TABLE tally_voucher_logs_new RENAME TO tally_voucher_logs;

CREATE UNIQUE INDEX IF NOT EXISTS idx_tally_active_push
    ON tally_voucher_logs(shipment_id, entry_kind)
    WHERE status IN ('PUSHING','PUSHED','UNKNOWN','INCIDENT','MANUAL_DONE');

CREATE INDEX IF NOT EXISTS idx_tally_logs_shipment
    ON tally_voucher_logs(shipment_id, entry_kind, pushed_at);

ALTER TABLE tally_settings ADD COLUMN require_delivery_for_push INTEGER NOT NULL DEFAULT 1;
