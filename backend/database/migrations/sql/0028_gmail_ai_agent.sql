-- Migration 0028: Gmail AI Agent staging, encrypted attachments, and Verify & Approve proposals

-- 1. Ingested Gmail messages staged for preparation and AI extraction
CREATE TABLE IF NOT EXISTS gmail_agent_emails (
    id TEXT PRIMARY KEY NOT NULL,
    gmail_message_id TEXT NOT NULL UNIQUE,
    gmail_thread_id TEXT NOT NULL DEFAULT '',
    from_header TEXT NOT NULL DEFAULT '',
    forwarded_from TEXT NOT NULL DEFAULT '',
    subject TEXT NOT NULL DEFAULT '',
    received_at TEXT NOT NULL DEFAULT '',
    snippet TEXT NOT NULL DEFAULT '',
    body_text TEXT NOT NULL DEFAULT '',
    processing_status TEXT NOT NULL DEFAULT 'PENDING_PREP'
        CHECK (processing_status IN ('PENDING_PREP', 'PENDING_AI', 'PROCESSED', 'IGNORED', 'FAILED')),
    error_message TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

-- 2. Encrypted email attachments and extracted preparation text
CREATE TABLE IF NOT EXISTS gmail_agent_attachments (
    id TEXT PRIMARY KEY NOT NULL,
    email_id TEXT NOT NULL REFERENCES gmail_agent_emails(id) ON DELETE CASCADE,
    gmail_attachment_id TEXT NOT NULL DEFAULT '',
    filename TEXT NOT NULL,
    mime_type TEXT NOT NULL,
    size_bytes INTEGER NOT NULL DEFAULT 0,
    encrypted_payload BLOB,
    extracted_text TEXT NOT NULL DEFAULT '',
    prep_status TEXT NOT NULL DEFAULT 'PENDING'
        CHECK (prep_status IN ('PENDING', 'READY', 'UNSUPPORTED', 'FAILED')),
    prep_error TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

-- 3. Staged shipment/invoice proposals (1 email = 1 shipment/proposal enforced via UNIQUE(email_id))
CREATE TABLE IF NOT EXISTS gmail_agent_proposals (
    id TEXT PRIMARY KEY NOT NULL,
    email_id TEXT NOT NULL UNIQUE REFERENCES gmail_agent_emails(id) ON DELETE CASCADE,
    proposal_action TEXT NOT NULL
        CHECK (proposal_action IN ('CREATE_SHIPMENT', 'UPDATE_SHIPMENT', 'NO_ACTION')),
    doc_category TEXT NOT NULL
        CHECK (doc_category IN ('PRE_ALERT', 'UPCOMING_SHIPMENT', 'COMMERCIAL_INVOICE', 'BL_DETAILS', 'MIXED', 'UNRELATED')),
    matched_shipment_id TEXT REFERENCES shipments(id) ON DELETE SET NULL,
    match_reason TEXT NOT NULL DEFAULT '',
    resolved_supplier_id TEXT REFERENCES suppliers(id) ON DELETE SET NULL,
    extracted_json TEXT NOT NULL,
    diff_json TEXT NOT NULL DEFAULT '{}',
    missing_masters_json TEXT NOT NULL DEFAULT '{}',
    approval_status TEXT NOT NULL DEFAULT 'PENDING_REVIEW'
        CHECK (approval_status IN ('PENDING_REVIEW', 'NEEDS_MASTER_DATA', 'APPROVED', 'REJECTED', 'IGNORED')),
    approved_shipment_id TEXT NOT NULL DEFAULT '',
    approved_invoice_id TEXT NOT NULL DEFAULT '',
    reviewed_by TEXT NOT NULL DEFAULT '',
    reviewed_at TEXT NOT NULL DEFAULT '',
    rejection_reason TEXT NOT NULL DEFAULT '',
    model_used TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE INDEX IF NOT EXISTS idx_gmail_emails_status
    ON gmail_agent_emails(processing_status, received_at DESC);

CREATE INDEX IF NOT EXISTS idx_gmail_attachments_email
    ON gmail_agent_attachments(email_id, prep_status);

CREATE INDEX IF NOT EXISTS idx_gmail_proposals_status
    ON gmail_agent_proposals(approval_status, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_gmail_proposals_shipment
    ON gmail_agent_proposals(matched_shipment_id);
