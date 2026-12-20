-- Migration 0039: Gmail AI Agent 2.0 Multi-Proposal Rebuild & Self-Learning Vendor Memory (Phase 3 / Pillar 3)

-- Rebuild gmail_agent_proposals atomically (runner.go disables foreign_keys outside tx and runs PRAGMA foreign_key_check after)
CREATE TABLE gmail_agent_proposals_new (
    id TEXT PRIMARY KEY NOT NULL,
    email_id TEXT NOT NULL REFERENCES gmail_agent_emails(id) ON DELETE CASCADE,
    proposal_seq INTEGER NOT NULL DEFAULT 1,
    source_attachment_key TEXT NOT NULL DEFAULT '',
    source_attachment_ids_json TEXT NOT NULL DEFAULT '[]',
    proposal_action TEXT NOT NULL
        CHECK (proposal_action IN (
            'CREATE_SHIPMENT',
            'UPDATE_SHIPMENT',
            'NO_ACTION',
            'STAGE_BOE',
            'STAGE_EXPENSE_BILL',
            'DRAFT_CUSTOMS_REPLY',
            'STAGE_PAYMENT',
            'ATTACH_COMPLIANCE_DOC'
        )),
    doc_category TEXT NOT NULL
        CHECK (doc_category IN (
            'PRE_ALERT',
            'UPCOMING_SHIPMENT',
            'COMMERCIAL_INVOICE',
            'BL_DETAILS',
            'MIXED',
            'UNRELATED',
            'BOE_COPY',
            'CHA_BILL',
            'FREIGHT_BILL',
            'CUSTOMS_QUERY',
            'PAYMENT_ADVICE',
            'COMPLIANCE_CERT',
            'MIXED_BUNDLE'
        )),
    matched_shipment_id TEXT REFERENCES shipments(id) ON DELETE SET NULL,
    match_reason TEXT NOT NULL DEFAULT '',
    resolved_supplier_id TEXT REFERENCES suppliers(id) ON DELETE SET NULL,
    extracted_json TEXT NOT NULL,
    raw_extracted_json TEXT NOT NULL DEFAULT '{}',
    sub_payload_json TEXT NOT NULL DEFAULT '{}',
    applied_vendor_rules_json TEXT NOT NULL DEFAULT '[]',
    diff_json TEXT NOT NULL DEFAULT '{}',
    missing_masters_json TEXT NOT NULL DEFAULT '{}',
    approval_status TEXT NOT NULL DEFAULT 'PENDING_REVIEW'
        CHECK (approval_status IN (
            'PENDING_REVIEW',
            'NEEDS_MASTER_DATA',
            'APPROVED',
            'REJECTED',
            'IGNORED',
            'OBSOLETE'
        )),
    approved_shipment_id TEXT NOT NULL DEFAULT '',
    approved_invoice_id TEXT NOT NULL DEFAULT '',
    approved_entity_type TEXT NOT NULL DEFAULT '',
    approved_entity_id TEXT NOT NULL DEFAULT '',
    reviewed_by TEXT NOT NULL DEFAULT '',
    reviewed_at TEXT NOT NULL DEFAULT '',
    rejection_reason TEXT NOT NULL DEFAULT '',
    model_used TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    UNIQUE(email_id, source_attachment_key)
);

INSERT INTO gmail_agent_proposals_new (
    id, email_id, proposal_seq, source_attachment_key, source_attachment_ids_json,
    proposal_action, doc_category, matched_shipment_id, match_reason,
    resolved_supplier_id, extracted_json, raw_extracted_json, sub_payload_json,
    applied_vendor_rules_json, diff_json, missing_masters_json,
    approval_status, approved_shipment_id, approved_invoice_id,
    approved_entity_type, approved_entity_id,
    reviewed_by, reviewed_at, rejection_reason, model_used,
    created_at, updated_at
)
SELECT
    id, email_id, 1, 'EMAIL_SHIPMENT', '[]',
    proposal_action, doc_category, matched_shipment_id, match_reason,
    resolved_supplier_id, extracted_json, extracted_json, '{}',
    '[]', diff_json, missing_masters_json,
    approval_status, approved_shipment_id, approved_invoice_id,
    CASE WHEN approved_shipment_id != '' THEN 'SHIPMENT' ELSE '' END,
    CASE WHEN approved_shipment_id != '' THEN approved_shipment_id ELSE '' END,
    reviewed_by, reviewed_at, rejection_reason, model_used,
    created_at, updated_at
FROM gmail_agent_proposals;

DROP TABLE gmail_agent_proposals;
ALTER TABLE gmail_agent_proposals_new RENAME TO gmail_agent_proposals;

CREATE INDEX IF NOT EXISTS idx_gmail_proposals_status
    ON gmail_agent_proposals(approval_status, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_gmail_proposals_shipment
    ON gmail_agent_proposals(matched_shipment_id);

CREATE INDEX IF NOT EXISTS idx_gmail_proposals_email_seq
    ON gmail_agent_proposals(email_id, proposal_seq);

-- Self-Learning Vendor Memory tables
CREATE TABLE IF NOT EXISTS ai_vendor_profiles (
    id TEXT PRIMARY KEY NOT NULL,
    entity_kind TEXT NOT NULL CHECK (entity_kind IN ('SUPPLIER', 'SERVICE_PROVIDER', 'SENDER_DOMAIN')),
    entity_id TEXT NOT NULL DEFAULT '',
    sender_domain TEXT NOT NULL DEFAULT '' COLLATE NOCASE,
    sender_email TEXT NOT NULL DEFAULT '' COLLATE NOCASE,
    display_name TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE TABLE IF NOT EXISTS ai_vendor_rules (
    id TEXT PRIMARY KEY NOT NULL,
    vendor_profile_id TEXT NOT NULL REFERENCES ai_vendor_profiles(id) ON DELETE CASCADE,
    rule_type TEXT NOT NULL CHECK (rule_type IN (
        'EXPENSE_TYPE_ALIAS',
        'PART_COLUMN_HINT',
        'CURRENCY_DEFAULT',
        'INCOTERM_DEFAULT',
        'FIELD_HINT',
        'CUSTOM_INSTRUCTION'
    )),
    source_pattern TEXT NOT NULL,
    target_value TEXT NOT NULL,
    confidence REAL NOT NULL DEFAULT 0.50,
    source_kind TEXT NOT NULL DEFAULT 'AUTO_LEARNED' CHECK (source_kind IN ('AUTO_LEARNED', 'USER_CONFIRMED', 'MANUAL')),
    hit_count INTEGER NOT NULL DEFAULT 1,
    is_enabled INTEGER NOT NULL DEFAULT 1 CHECK (is_enabled IN (0, 1)),
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE TABLE IF NOT EXISTS ai_correction_events (
    id TEXT PRIMARY KEY NOT NULL,
    vendor_profile_id TEXT REFERENCES ai_vendor_profiles(id) ON DELETE SET NULL,
    proposal_id TEXT NOT NULL DEFAULT '',
    rule_type TEXT NOT NULL,
    field_name TEXT NOT NULL,
    raw_value TEXT NOT NULL DEFAULT '',
    corrected_value TEXT NOT NULL DEFAULT '',
    promoted_rule_id TEXT NOT NULL DEFAULT '',
    created_by TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE INDEX IF NOT EXISTS idx_ai_vendor_profiles_lookup
    ON ai_vendor_profiles(entity_kind, entity_id, sender_domain);

CREATE UNIQUE INDEX IF NOT EXISTS idx_ai_vendor_profiles_entity_uniq
    ON ai_vendor_profiles(entity_kind, entity_id)
    WHERE entity_id != '';

CREATE UNIQUE INDEX IF NOT EXISTS idx_ai_vendor_profiles_domain_uniq
    ON ai_vendor_profiles(sender_domain)
    WHERE entity_id = '' AND sender_domain != '';

CREATE INDEX IF NOT EXISTS idx_ai_vendor_rules_profile
    ON ai_vendor_rules(vendor_profile_id, is_enabled, confidence DESC);

CREATE UNIQUE INDEX IF NOT EXISTS idx_ai_vendor_rules_uniq
    ON ai_vendor_rules(vendor_profile_id, rule_type, source_pattern COLLATE NOCASE);

CREATE INDEX IF NOT EXISTS idx_ai_correction_events_profile
    ON ai_correction_events(vendor_profile_id, rule_type, field_name, created_at DESC);
