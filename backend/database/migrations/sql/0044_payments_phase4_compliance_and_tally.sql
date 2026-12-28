-- Migration 0044: Phase 4 Payments — FEMA Contract Due-Date Extensions, AD Bank Tally Ledger, Tally Payment Settings & Push Logs

ALTER TABLE shipments ADD COLUMN contract_due_date TEXT;
ALTER TABLE shipments ADD COLUMN bank_extended_due_date TEXT;
ALTER TABLE shipments ADD COLUMN fema_extension_remarks TEXT NOT NULL DEFAULT '';

ALTER TABLE company_bank_accounts ADD COLUMN tally_ledger_name TEXT NOT NULL DEFAULT '';

ALTER TABLE tally_settings ADD COLUMN payment_voucher_type TEXT NOT NULL DEFAULT 'Payment';
ALTER TABLE tally_settings ADD COLUMN forex_gain_ledger TEXT NOT NULL DEFAULT 'Foreign Exchange Gain';
ALTER TABLE tally_settings ADD COLUMN forex_loss_ledger TEXT NOT NULL DEFAULT 'Foreign Exchange Loss';
ALTER TABLE tally_settings ADD COLUMN bank_charges_ledger TEXT NOT NULL DEFAULT 'Bank Charges';

CREATE TABLE IF NOT EXISTS tally_payment_logs (
    id TEXT PRIMARY KEY,
    payment_id TEXT NOT NULL REFERENCES payments(id),
    voucher_type TEXT NOT NULL,
    voucher_date TEXT NOT NULL,
    total_amount_inr INTEGER NOT NULL,
    primary_ref_no TEXT NOT NULL,
    party_ledger_name TEXT NOT NULL DEFAULT '',
    bank_ledger_name TEXT NOT NULL DEFAULT '',
    narration TEXT NOT NULL,
    remote_id TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('PUSHING','PUSHED','UNKNOWN','INCIDENT','FAILED','XML_EXPORTED','RESET','MANUAL_DONE')),
    tally_master_id TEXT NOT NULL DEFAULT '',
    tally_voucher_number TEXT NOT NULL DEFAULT '',
    tally_company_guid TEXT NOT NULL DEFAULT '',
    altered_count INTEGER NOT NULL DEFAULT 0,
    source_hash TEXT NOT NULL DEFAULT '',
    request_xml TEXT NOT NULL,
    response_xml TEXT NOT NULL DEFAULT '',
    error_message TEXT NOT NULL DEFAULT '',
    pushed_by TEXT NOT NULL,
    pushed_at TEXT NOT NULL,
    reset_reason TEXT NOT NULL DEFAULT '',
    reset_by TEXT NOT NULL DEFAULT '',
    reset_at TEXT NOT NULL DEFAULT ''
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_tally_payment_active_push
    ON tally_payment_logs(payment_id)
    WHERE status IN ('PUSHING','PUSHED','UNKNOWN','INCIDENT','MANUAL_DONE');

CREATE INDEX IF NOT EXISTS idx_tally_payment_logs_pay
    ON tally_payment_logs(payment_id, pushed_at);
