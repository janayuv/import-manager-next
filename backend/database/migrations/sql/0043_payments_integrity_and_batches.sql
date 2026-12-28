-- Migration 0043: Payments Integrity, Multi-AD Bank Accounts, FY Voucher Counters, Approval Batches, and Attachments

-- 1. Atomic Financial-Year Voucher Counters (e.g. PAY/26-27/0001)
CREATE TABLE IF NOT EXISTS payment_voucher_counters (
    fy_key TEXT PRIMARY KEY NOT NULL,
    last_seq INTEGER NOT NULL DEFAULT 0,
    updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- 2. Company AD Bank Accounts (supports multiple AD banks per company: Shinhan, KEB Hana, Citi, etc.)
CREATE TABLE IF NOT EXISTS company_bank_accounts (
    id TEXT PRIMARY KEY NOT NULL,
    bank_name TEXT NOT NULL,
    account_number TEXT NOT NULL DEFAULT '',
    branch_name TEXT NOT NULL DEFAULT '',
    ifsc_code TEXT NOT NULL DEFAULT '',
    swift_code TEXT NOT NULL DEFAULT '',
    ad_code TEXT NOT NULL DEFAULT '',
    supported_currencies TEXT NOT NULL DEFAULT 'USD,EUR,KRW,INR',
    is_default INTEGER NOT NULL DEFAULT 0 CHECK (is_default IN (0, 1)),
    is_active INTEGER NOT NULL DEFAULT 1 CHECK (is_active IN (0, 1)),
    notes TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

INSERT OR IGNORE INTO company_bank_accounts (
    id, bank_name, account_number, branch_name, ifsc_code, swift_code, is_default, is_active
)
SELECT
    'bank_primary_' || id, bank_name, account_number, bank_branch, ifsc_code, swift_code, 1, 1
FROM company_profile
WHERE TRIM(COALESCE(bank_name, '')) != ''
LIMIT 1;

-- 3. Multi-Supplier Monthly Payment Approval Batches
CREATE TABLE IF NOT EXISTS payment_approval_batches (
    id TEXT PRIMARY KEY NOT NULL,
    batch_number TEXT NOT NULL UNIQUE,
    batch_month TEXT NOT NULL DEFAULT '',
    title TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'DRAFT' CHECK (status IN ('DRAFT', 'APPROVED', 'COMPLETED', 'CANCELLED')),
    notes TEXT NOT NULL DEFAULT '',
    created_by TEXT NOT NULL DEFAULT '',
    approved_by TEXT NOT NULL DEFAULT '',
    approved_at TEXT,
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- 4. Payment Document Attachments (SWIFT MT103, Debit Advice, Signed Annexure, Form 145/146)
CREATE TABLE IF NOT EXISTS payment_attachments (
    id TEXT PRIMARY KEY NOT NULL,
    payment_id TEXT NOT NULL,
    doc_type TEXT NOT NULL DEFAULT 'BANK_ADVICE',
    file_name TEXT NOT NULL,
    file_path TEXT NOT NULL,
    mime_type TEXT NOT NULL DEFAULT '',
    file_size INTEGER NOT NULL DEFAULT 0,
    uploaded_by TEXT NOT NULL DEFAULT '',
    uploaded_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (payment_id) REFERENCES payments(id) ON DELETE CASCADE
);

-- 5. Rebuild payments table to allow ADVANCE_ADJUSTMENT payment_type and add lifecycle/FX/bank/batch columns
CREATE TABLE payments_new (
    id TEXT PRIMARY KEY NOT NULL,
    voucher_number TEXT NOT NULL UNIQUE,
    payment_date TEXT NOT NULL,
    supplier_id TEXT NOT NULL,
    payment_type TEXT NOT NULL CHECK (payment_type IN ('PO_ADVANCE', 'SINGLE_INVOICE', 'MULTI_INVOICE_BATCH', 'ADVANCE_ADJUSTMENT')),
    payment_mode TEXT NOT NULL DEFAULT 'WIRE_TRANSFER' CHECK (payment_mode IN ('WIRE_TRANSFER', 'TT', 'RTGS', 'NEFT', 'LC', 'CHEQUE', 'CASH')),
    currency TEXT NOT NULL DEFAULT 'USD',
    exchange_rate REAL NOT NULL DEFAULT 1.0,
    inr_equivalent REAL,
    total_amount REAL NOT NULL CHECK (total_amount >= 0),
    bank_account_id TEXT,
    bank_name TEXT NOT NULL DEFAULT '',
    bank_account_no TEXT NOT NULL DEFAULT '',
    reference_number TEXT NOT NULL DEFAULT '',
    value_date TEXT,
    rbi_purpose_code TEXT NOT NULL DEFAULT '',
    bank_charges_bearer TEXT NOT NULL DEFAULT 'OUR' CHECK (bank_charges_bearer IN ('OUR', 'SHA', 'BEN')),
    bank_charges_amount REAL NOT NULL DEFAULT 0.0 CHECK (bank_charges_amount >= 0),
    beneficiary_name TEXT NOT NULL DEFAULT '',
    beneficiary_bank TEXT NOT NULL DEFAULT '',
    beneficiary_account TEXT NOT NULL DEFAULT '',
    beneficiary_swift TEXT NOT NULL DEFAULT '',
    beneficiary_iban TEXT NOT NULL DEFAULT '',
    approval_batch_id TEXT,
    status TEXT NOT NULL DEFAULT 'PROCESSED' CHECK (status IN ('DRAFT', 'PROCESSED', 'CANCELLED')),
    notes TEXT,
    created_by TEXT,
    prepared_by TEXT NOT NULL DEFAULT '',
    checked_by TEXT NOT NULL DEFAULT '',
    approved_by TEXT NOT NULL DEFAULT '',
    cancelled_at TEXT,
    cancelled_by TEXT,
    cancel_reason TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at TEXT,
    deleted_by TEXT,
    FOREIGN KEY (supplier_id) REFERENCES suppliers(id)
);

INSERT INTO payments_new (
    id, voucher_number, payment_date, supplier_id, payment_type, payment_mode,
    currency, exchange_rate, inr_equivalent, total_amount, bank_name, bank_account_no, reference_number,
    beneficiary_name, beneficiary_bank, beneficiary_account, beneficiary_swift, beneficiary_iban,
    status, notes, created_by, prepared_by, created_at, updated_at, deleted_at, deleted_by
)
SELECT
    id, voucher_number, payment_date, supplier_id, payment_type, payment_mode,
    currency, exchange_rate,
    CASE
        WHEN UPPER(TRIM(currency)) = 'INR' THEN ROUND(total_amount, 2)
        WHEN exchange_rate > 0 AND exchange_rate != 1.0 THEN ROUND(total_amount * exchange_rate, 2)
        ELSE NULL
    END,
    total_amount, bank_name, bank_account_no, reference_number,
    beneficiary_name, beneficiary_bank, beneficiary_account, beneficiary_swift, beneficiary_iban,
    status, notes, created_by, COALESCE(created_by, ''), created_at, updated_at, deleted_at, deleted_by
FROM payments;

DROP TABLE payments;
ALTER TABLE payments_new RENAME TO payments;

CREATE INDEX IF NOT EXISTS idx_payments_supplier ON payments(supplier_id);
CREATE INDEX IF NOT EXISTS idx_payments_date ON payments(payment_date);
CREATE INDEX IF NOT EXISTS idx_payments_deleted ON payments(deleted_at);
CREATE INDEX IF NOT EXISTS idx_payments_status ON payments(status);
CREATE INDEX IF NOT EXISTS idx_payments_batch ON payments(approval_batch_id);
CREATE INDEX IF NOT EXISTS idx_payments_bank_account ON payments(bank_account_id);
CREATE INDEX IF NOT EXISTS idx_payment_attachments_payment ON payment_attachments(payment_id);

-- 6. Supplier default payment terms (days)
ALTER TABLE suppliers ADD COLUMN default_payment_terms_days INTEGER NOT NULL DEFAULT 30;
