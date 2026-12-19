-- Migration 0035: Expense Condition Rules, Exempt Incoterms, Shipment Waivers, and Service Provider GST Treatment & State Backfill

CREATE TABLE IF NOT EXISTS expense_condition_rules (
    id TEXT PRIMARY KEY,
    cargo_category TEXT NOT NULL DEFAULT '*' CHECK (cargo_category IN ('*','AIR','FCL','LCL')),
    incoterm TEXT NOT NULL DEFAULT '*' COLLATE NOCASE CHECK (incoterm <> ''),
    expense_type_id TEXT NOT NULL REFERENCES expense_types(id),
    default_service_provider_id TEXT REFERENCES service_providers(id),
    is_required INTEGER NOT NULL DEFAULT 1 CHECK (is_required IN (0,1)),
    sort_order INTEGER NOT NULL DEFAULT 100,
    is_active INTEGER NOT NULL DEFAULT 1 CHECK (is_active IN (0,1)),
    remarks TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    deleted_at TEXT,
    deleted_by TEXT
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_ecr_active_unique
    ON expense_condition_rules(cargo_category, incoterm, expense_type_id)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_ecr_lookup
    ON expense_condition_rules(is_active, deleted_at, sort_order);

CREATE TABLE IF NOT EXISTS expense_check_exempt_incoterms (
    incoterm TEXT PRIMARY KEY COLLATE NOCASE,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    created_by TEXT NOT NULL DEFAULT 'system'
);

INSERT OR IGNORE INTO expense_check_exempt_incoterms (incoterm) VALUES ('DDP'), ('DAP');

CREATE TABLE IF NOT EXISTS shipment_expense_waivers (
    id TEXT PRIMARY KEY,
    shipment_id TEXT NOT NULL REFERENCES shipments(id),
    expense_type_id TEXT NOT NULL REFERENCES expense_types(id),
    reason TEXT NOT NULL,
    waived_by TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
    deleted_at TEXT,
    deleted_by TEXT
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_sew_active
    ON shipment_expense_waivers(shipment_id, expense_type_id)
    WHERE deleted_at IS NULL;

ALTER TABLE service_providers
    ADD COLUMN gst_treatment TEXT NOT NULL DEFAULT 'AUTO'
    CHECK (gst_treatment IN ('AUTO','UNREGISTERED','EXEMPT','OVERSEAS','RCM'));

INSERT INTO audit_logs (table_name, "tableName", row_id, action, user_id, before_json, after_json, metadata, created_at)
SELECT
    'service_providers',
    'service_providers',
    id,
    'UPDATE',
    'migration:0035',
    json_object('state', COALESCE(state, ''), 'gstin', UPPER(TRIM(gstin))),
    json_object('state', derived_state, 'gstin', UPPER(TRIM(gstin))),
    json_object('source', 'migration:0035', 'reason', 'gstin_state_backfill'),
    CURRENT_TIMESTAMP
FROM (
    SELECT
        id,
        state,
        gstin,
        CASE substr(UPPER(TRIM(gstin)), 1, 2)
            WHEN '01' THEN 'Jammu & Kashmir'
            WHEN '02' THEN 'Himachal Pradesh'
            WHEN '03' THEN 'Punjab'
            WHEN '04' THEN 'Chandigarh'
            WHEN '05' THEN 'Uttarakhand'
            WHEN '06' THEN 'Haryana'
            WHEN '07' THEN 'Delhi'
            WHEN '08' THEN 'Rajasthan'
            WHEN '09' THEN 'Uttar Pradesh'
            WHEN '10' THEN 'Bihar'
            WHEN '11' THEN 'Sikkim'
            WHEN '12' THEN 'Arunachal Pradesh'
            WHEN '13' THEN 'Nagaland'
            WHEN '14' THEN 'Manipur'
            WHEN '15' THEN 'Mizoram'
            WHEN '16' THEN 'Tripura'
            WHEN '17' THEN 'Meghalaya'
            WHEN '18' THEN 'Assam'
            WHEN '19' THEN 'West Bengal'
            WHEN '20' THEN 'Jharkhand'
            WHEN '21' THEN 'Odisha'
            WHEN '22' THEN 'Chhattisgarh'
            WHEN '23' THEN 'Madhya Pradesh'
            WHEN '24' THEN 'Gujarat'
            WHEN '25' THEN 'Daman & Diu'
            WHEN '26' THEN 'Dadra & Nagar Haveli and Daman & Diu'
            WHEN '27' THEN 'Maharashtra'
            WHEN '28' THEN 'Andhra Pradesh'
            WHEN '29' THEN 'Karnataka'
            WHEN '30' THEN 'Goa'
            WHEN '31' THEN 'Lakshadweep'
            WHEN '32' THEN 'Kerala'
            WHEN '33' THEN 'Tamil Nadu'
            WHEN '34' THEN 'Puducherry'
            WHEN '35' THEN 'Andaman & Nicobar Islands'
            WHEN '36' THEN 'Telangana'
            WHEN '37' THEN 'Andhra Pradesh'
            WHEN '38' THEN 'Ladakh'
            WHEN '97' THEN 'Other Territory'
            WHEN '99' THEN 'Centre Jurisdiction'
            ELSE state
        END AS derived_state
    FROM service_providers
    WHERE length(TRIM(COALESCE(gstin, ''))) = 15
      AND substr(UPPER(TRIM(gstin)), 1, 2) IN (
        '01','02','03','04','05','06','07','08','09','10',
        '11','12','13','14','15','16','17','18','19','20',
        '21','22','23','24','25','26','27','28','29','30',
        '31','32','33','34','35','36','37','38','97','99'
      )
)
WHERE COALESCE(state, '') <> derived_state;

UPDATE service_providers
SET state = CASE substr(UPPER(TRIM(gstin)), 1, 2)
    WHEN '01' THEN 'Jammu & Kashmir'
    WHEN '02' THEN 'Himachal Pradesh'
    WHEN '03' THEN 'Punjab'
    WHEN '04' THEN 'Chandigarh'
    WHEN '05' THEN 'Uttarakhand'
    WHEN '06' THEN 'Haryana'
    WHEN '07' THEN 'Delhi'
    WHEN '08' THEN 'Rajasthan'
    WHEN '09' THEN 'Uttar Pradesh'
    WHEN '10' THEN 'Bihar'
    WHEN '11' THEN 'Sikkim'
    WHEN '12' THEN 'Arunachal Pradesh'
    WHEN '13' THEN 'Nagaland'
    WHEN '14' THEN 'Manipur'
    WHEN '15' THEN 'Mizoram'
    WHEN '16' THEN 'Tripura'
    WHEN '17' THEN 'Meghalaya'
    WHEN '18' THEN 'Assam'
    WHEN '19' THEN 'West Bengal'
    WHEN '20' THEN 'Jharkhand'
    WHEN '21' THEN 'Odisha'
    WHEN '22' THEN 'Chhattisgarh'
    WHEN '23' THEN 'Madhya Pradesh'
    WHEN '24' THEN 'Gujarat'
    WHEN '25' THEN 'Daman & Diu'
    WHEN '26' THEN 'Dadra & Nagar Haveli and Daman & Diu'
    WHEN '27' THEN 'Maharashtra'
    WHEN '28' THEN 'Andhra Pradesh'
    WHEN '29' THEN 'Karnataka'
    WHEN '30' THEN 'Goa'
    WHEN '31' THEN 'Lakshadweep'
    WHEN '32' THEN 'Kerala'
    WHEN '33' THEN 'Tamil Nadu'
    WHEN '34' THEN 'Puducherry'
    WHEN '35' THEN 'Andaman & Nicobar Islands'
    WHEN '36' THEN 'Telangana'
    WHEN '37' THEN 'Andhra Pradesh'
    WHEN '38' THEN 'Ladakh'
    WHEN '97' THEN 'Other Territory'
    WHEN '99' THEN 'Centre Jurisdiction'
    ELSE state
END
WHERE length(TRIM(COALESCE(gstin, ''))) = 15
  AND substr(UPPER(TRIM(gstin)), 1, 2) IN (
    '01','02','03','04','05','06','07','08','09','10',
    '11','12','13','14','15','16','17','18','19','20',
    '21','22','23','24','25','26','27','28','29','30',
    '31','32','33','34','35','36','37','38','97','99'
  );

-- Delete protection triggers mirroring 0013_foreign_key_delete_protection.sql
CREATE TRIGGER IF NOT EXISTS trg_prevent_delete_expense_type_with_condition_rules
BEFORE DELETE ON expense_types
FOR EACH ROW
WHEN (SELECT COUNT(*) FROM expense_condition_rules WHERE expense_type_id = OLD.id) > 0
BEGIN
    SELECT RAISE(ABORT, 'FOREIGN KEY RESTRICTION: cannot delete expense type while referencing expense condition rules exist');
END;

CREATE TRIGGER IF NOT EXISTS trg_prevent_delete_expense_type_with_waivers
BEFORE DELETE ON expense_types
FOR EACH ROW
WHEN (SELECT COUNT(*) FROM shipment_expense_waivers WHERE expense_type_id = OLD.id) > 0
BEGIN
    SELECT RAISE(ABORT, 'FOREIGN KEY RESTRICTION: cannot delete expense type while referencing shipment expense waivers exist');
END;

CREATE TRIGGER IF NOT EXISTS trg_prevent_delete_service_provider_with_condition_rules
BEFORE DELETE ON service_providers
FOR EACH ROW
WHEN (SELECT COUNT(*) FROM expense_condition_rules WHERE default_service_provider_id = OLD.id) > 0
BEGIN
    SELECT RAISE(ABORT, 'FOREIGN KEY RESTRICTION: cannot delete service provider while referencing expense condition rules exist');
END;

CREATE TRIGGER IF NOT EXISTS trg_prevent_delete_shipment_with_expense_waivers
BEFORE DELETE ON shipments
FOR EACH ROW
WHEN (SELECT COUNT(*) FROM shipment_expense_waivers WHERE shipment_id = OLD.id) > 0
BEGIN
    SELECT RAISE(ABORT, 'FOREIGN KEY RESTRICTION: cannot delete shipment while referencing shipment expense waivers exist');
END;
