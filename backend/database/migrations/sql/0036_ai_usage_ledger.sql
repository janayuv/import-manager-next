-- Migration 0036: AI Usage & Cost Telemetry Ledger (Phase 0a)

CREATE TABLE IF NOT EXISTS ai_usage_ledger (
    id TEXT PRIMARY KEY NOT NULL,
    user_id TEXT NOT NULL DEFAULT '',
    feature_tag TEXT NOT NULL,
    provider TEXT NOT NULL,
    model TEXT NOT NULL,
    prompt_tokens INTEGER NOT NULL DEFAULT 0,
    completion_tokens INTEGER NOT NULL DEFAULT 0,
    latency_ms INTEGER NOT NULL DEFAULT 0,
    status TEXT NOT NULL CHECK (status IN ('SUCCESS', 'ERROR', 'CANCELLED')),
    error_summary TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE INDEX IF NOT EXISTS idx_ai_usage_created
    ON ai_usage_ledger(created_at DESC, feature_tag);

CREATE INDEX IF NOT EXISTS idx_ai_usage_provider_day
    ON ai_usage_ledger(provider, created_at DESC);
