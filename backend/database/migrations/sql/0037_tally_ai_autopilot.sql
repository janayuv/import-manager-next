-- Migration 0037: AI Tally Prime & GST/TDS Accounting Autopilot (Phase 1 / Pillar 5)

ALTER TABLE tally_settings
    ADD COLUMN ai_firewall_strict_block INTEGER NOT NULL DEFAULT 0
    CHECK (ai_firewall_strict_block IN (0, 1));

CREATE TABLE IF NOT EXISTS tally_ai_mapping_suggestions (
    id TEXT PRIMARY KEY NOT NULL,
    mapping_kind TEXT NOT NULL CHECK (mapping_kind IN ('SUPPLIER', 'CATEGORY', 'SERVICE_PROVIDER', 'EXPENSE_TYPE')),
    source_entity_id TEXT NOT NULL,
    source_entity_name TEXT NOT NULL DEFAULT '',
    shipment_mode TEXT NOT NULL DEFAULT '' COLLATE NOCASE,
    suggested_ledger TEXT NOT NULL,
    suggested_tds_ledger TEXT NOT NULL DEFAULT '',
    suggested_line_ref_source TEXT NOT NULL DEFAULT '',
    suggested_narration_label TEXT NOT NULL DEFAULT '',
    confidence REAL NOT NULL DEFAULT 0.0,
    rationale TEXT NOT NULL DEFAULT '',
    source_engine TEXT NOT NULL DEFAULT 'DETERMINISTIC' CHECK (source_engine IN ('DETERMINISTIC', 'AI')),
    status TEXT NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING', 'ACCEPTED', 'REJECTED')),
    model_used TEXT NOT NULL DEFAULT '',
    reviewed_by TEXT NOT NULL DEFAULT '',
    reviewed_at TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE TABLE IF NOT EXISTS tally_ai_audit_runs (
    id TEXT PRIMARY KEY NOT NULL,
    target_kind TEXT NOT NULL CHECK (target_kind IN ('SHIPMENT_VOUCHER', 'EXPENSE_VOUCHER')),
    target_id TEXT NOT NULL,
    entry_kind TEXT NOT NULL DEFAULT '',
    cache_key TEXT NOT NULL DEFAULT '',
    source_hash TEXT NOT NULL DEFAULT '',
    rule_set_version TEXT NOT NULL DEFAULT 'v1',
    risk_level TEXT NOT NULL CHECK (risk_level IN ('CLEAN', 'INFO', 'WARN', 'HIGH_RISK')),
    summary TEXT NOT NULL DEFAULT '',
    model_used TEXT NOT NULL DEFAULT '',
    created_by TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE TABLE IF NOT EXISTS tally_ai_audit_findings (
    id TEXT PRIMARY KEY NOT NULL,
    audit_run_id TEXT NOT NULL REFERENCES tally_ai_audit_runs(id) ON DELETE CASCADE,
    rule_code TEXT NOT NULL,
    severity TEXT NOT NULL CHECK (severity IN ('INFO', 'WARN', 'HIGH_RISK')),
    source_engine TEXT NOT NULL CHECK (source_engine IN ('DETERMINISTIC', 'AI')),
    title TEXT NOT NULL,
    detail TEXT NOT NULL,
    recommended_fix TEXT NOT NULL DEFAULT '',
    acknowledged_by TEXT NOT NULL DEFAULT '',
    acknowledged_at TEXT NOT NULL DEFAULT '',
    acknowledge_reason TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_tally_ai_map_status
    ON tally_ai_mapping_suggestions(status, mapping_kind, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_tally_ai_audit_target
    ON tally_ai_audit_runs(target_kind, target_id, entry_kind, source_hash, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_tally_ai_audit_cache
    ON tally_ai_audit_runs(cache_key, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_tally_ai_findings_run
    ON tally_ai_audit_findings(audit_run_id, severity);
