-- Migration 0030: Open Cover Marine Insurance Intimation & Policy Tracking

CREATE TABLE IF NOT EXISTS shipment_insurance_intimations (
    id TEXT PRIMARY KEY NOT NULL,
    shipment_id TEXT NOT NULL UNIQUE REFERENCES shipments(id) ON DELETE CASCADE,
    incoterm TEXT NOT NULL DEFAULT '',
    is_buyer_scope INTEGER NOT NULL DEFAULT 1,
    decision TEXT NOT NULL DEFAULT 'PENDING'
        CHECK (decision IN ('PENDING', 'APPLY', 'NOT_REQUIRED')),
    decision_reason TEXT NOT NULL DEFAULT '',
    decided_by TEXT NOT NULL DEFAULT '',
    decided_at TEXT NOT NULL DEFAULT '',
    description_of_goods TEXT NOT NULL DEFAULT '',
    packaging TEXT NOT NULL DEFAULT '',
    invoice_currency TEXT NOT NULL DEFAULT '',
    invoice_value_fc REAL NOT NULL DEFAULT 0,
    cbic_rate_date TEXT NOT NULL DEFAULT '',
    cbic_exchange_rate REAL NOT NULL DEFAULT 0,
    cbic_notification_no TEXT NOT NULL DEFAULT '',
    invoice_value_inr REAL NOT NULL DEFAULT 0,
    invoice_value_plus_10_inr REAL NOT NULL DEFAULT 0,
    final_sum_insured_inr REAL NOT NULL DEFAULT 0,
    transit_mode TEXT NOT NULL DEFAULT '',
    location_from TEXT NOT NULL DEFAULT '',
    location_to TEXT NOT NULL DEFAULT '',
    port_of_loading TEXT NOT NULL DEFAULT '',
    port_of_discharge TEXT NOT NULL DEFAULT '',
    bl_awb_lr_gr_no TEXT NOT NULL DEFAULT '',
    bl_awb_lr_gr_date TEXT NOT NULL DEFAULT '',
    email_sent_at TEXT NOT NULL DEFAULT '',
    email_sent_to TEXT NOT NULL DEFAULT '',
    email_subject TEXT NOT NULL DEFAULT '',
    policy_number TEXT NOT NULL DEFAULT '',
    policy_date TEXT NOT NULL DEFAULT '',
    policy_entered_at TEXT NOT NULL DEFAULT '',
    policy_entered_by TEXT NOT NULL DEFAULT '',
    remarks TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%S', 'now', 'localtime')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%S', 'now', 'localtime'))
);

CREATE INDEX IF NOT EXISTS idx_sii_overdue
    ON shipment_insurance_intimations(decision, email_sent_at, policy_number);
