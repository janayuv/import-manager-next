-- Migration 0025: Shipment Clearance & Closure Wizard schema, 1:1 BOE links, and FK delete protection

-- 1. Extend shipments with 1:1 BOE link, forwarder, CHA, delivery order, and freight/liner status
ALTER TABLE shipments ADD COLUMN boe_id TEXT REFERENCES boe_details(id);
ALTER TABLE shipments ADD COLUMN forwarder_name TEXT NOT NULL DEFAULT '';
ALTER TABLE shipments ADD COLUMN cha_name TEXT NOT NULL DEFAULT '';
ALTER TABLE shipments ADD COLUMN do_number TEXT NOT NULL DEFAULT '';
ALTER TABLE shipments ADD COLUMN do_release_date TEXT NOT NULL DEFAULT '';
ALTER TABLE shipments ADD COLUMN do_status TEXT NOT NULL DEFAULT 'PENDING';
ALTER TABLE shipments ADD COLUMN freight_liner_charge_status TEXT NOT NULL DEFAULT 'PENDING';
ALTER TABLE shipments ADD COLUMN freight_liner_paid_date TEXT NOT NULL DEFAULT '';
ALTER TABLE shipments ADD COLUMN freight_liner_notes TEXT NOT NULL DEFAULT '';

-- Backfill shipments.boe_id from latest active boe_calculations.boe_id per shipment_id
UPDATE shipments
SET boe_id = (
    SELECT bc.boe_id
    FROM boe_calculations bc
    JOIN boe_details bd ON bd.id = bc.boe_id
    WHERE bc.shipment_id = shipments.id
      AND bc.deleted_at IS NULL
      AND bc.boe_id IS NOT NULL
      AND TRIM(bc.boe_id) != ''
    ORDER BY bc.created_at DESC, bc.id DESC
    LIMIT 1
)
WHERE deleted_at IS NULL
  AND boe_id IS NULL;

-- Ensure at most one active shipment claims each boe_id before creating unique partial index
UPDATE shipments
SET boe_id = NULL
WHERE deleted_at IS NULL
  AND boe_id IS NOT NULL
  AND id != (
      SELECT s2.id
      FROM shipments s2
      LEFT JOIN boe_calculations bc2
        ON bc2.shipment_id = s2.id
       AND bc2.boe_id = s2.boe_id
       AND bc2.deleted_at IS NULL
      WHERE s2.deleted_at IS NULL
        AND s2.boe_id = shipments.boe_id
      ORDER BY COALESCE(bc2.created_at, '') DESC, s2.id ASC
      LIMIT 1
  );

CREATE UNIQUE INDEX IF NOT EXISTS idx_shipments_active_boe_id
ON shipments(boe_id)
WHERE boe_id IS NOT NULL AND deleted_at IS NULL;

-- 2. Extend boe_details with First Copy vs Final Copy lifecycle columns
ALTER TABLE boe_details ADD COLUMN boe_stage TEXT NOT NULL DEFAULT 'FIRST_COPY';
ALTER TABLE boe_details ADD COLUMN first_copy_date TEXT NOT NULL DEFAULT '';
ALTER TABLE boe_details ADD COLUMN final_copy_date TEXT NOT NULL DEFAULT '';
ALTER TABLE boe_details ADD COLUMN ooc_date TEXT NOT NULL DEFAULT '';

UPDATE boe_details
SET boe_stage = 'FINAL_COPY'
WHERE deleted_at IS NULL
  AND COALESCE(duty_paid, 0) > 0
  AND (
      EXISTS (
          SELECT 1
          FROM shipments s
          WHERE s.boe_id = boe_details.id
            AND s.deleted_at IS NULL
            AND (
                LOWER(COALESCE(s.status, '')) IN ('ready-dly', 'delivered')
                OR TRIM(COALESCE(s.customs_ooc_date, '')) != ''
            )
      )
      OR EXISTS (
          SELECT 1
          FROM boe_calculations bc
          JOIN shipments s ON s.id = bc.shipment_id
          WHERE bc.boe_id = boe_details.id
            AND bc.deleted_at IS NULL
            AND s.deleted_at IS NULL
            AND (
                LOWER(COALESCE(s.status, '')) IN ('ready-dly', 'delivered')
                OR TRIM(COALESCE(s.customs_ooc_date, '')) != ''
            )
      )
  );

-- 3. Rebuild boe_attachments to make boe_calculation_id nullable (supports First Copy upload prior to duty calc)
--    and add boe_id + doc_category columns with backfill from boe_calculations.boe_id
CREATE TABLE IF NOT EXISTS boe_attachments_new (
    id TEXT PRIMARY KEY NOT NULL,
    boe_calculation_id TEXT,
    boe_id TEXT REFERENCES boe_details(id),
    doc_category TEXT NOT NULL DEFAULT 'OTHER',
    file_name TEXT NOT NULL,
    file_path TEXT NOT NULL,
    uploaded_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%S', 'now', 'localtime')),
    FOREIGN KEY (boe_calculation_id) REFERENCES boe_calculations(id) ON DELETE CASCADE
);

INSERT INTO boe_attachments_new (id, boe_calculation_id, boe_id, doc_category, file_name, file_path, uploaded_at)
SELECT
    ba.id,
    ba.boe_calculation_id,
    (
        SELECT bc.boe_id
        FROM boe_calculations bc
        JOIN boe_details bd ON bd.id = bc.boe_id
        WHERE bc.id = ba.boe_calculation_id
          AND bc.boe_id IS NOT NULL
          AND TRIM(bc.boe_id) != ''
        LIMIT 1
    ),
    'OTHER',
    ba.file_name,
    ba.file_path,
    ba.uploaded_at
FROM boe_attachments ba;

DROP TRIGGER IF EXISTS trg_prevent_delete_boe_calc_with_attachments;
DROP TABLE boe_attachments;
ALTER TABLE boe_attachments_new RENAME TO boe_attachments;

CREATE TRIGGER IF NOT EXISTS trg_prevent_delete_boe_calc_with_attachments
BEFORE DELETE ON boe_calculations
FOR EACH ROW
WHEN (SELECT COUNT(*) FROM boe_attachments WHERE boe_calculation_id = OLD.id) > 0
BEGIN
    SELECT RAISE(ABORT, 'FOREIGN KEY RESTRICTION: cannot delete BOE calculation while referencing attachments exist');
END;

CREATE INDEX IF NOT EXISTS idx_boe_attachments_calc_id
ON boe_attachments(boe_calculation_id);

CREATE INDEX IF NOT EXISTS idx_boe_attachments_boe_id
ON boe_attachments(boe_id);

-- 4. Shipment Clearance Wizard orchestration & per-activity state tables
CREATE TABLE IF NOT EXISTS shipment_clearance_workflows (
    id TEXT PRIMARY KEY NOT NULL,
    shipment_id TEXT NOT NULL UNIQUE REFERENCES shipments(id) ON DELETE CASCADE,
    current_step_key TEXT NOT NULL DEFAULT 'received_invoice',
    overall_status TEXT NOT NULL DEFAULT 'IN_PROGRESS' CHECK (overall_status IN ('IN_PROGRESS', 'READY_TO_FREEZE', 'FROZEN')),
    freeze_override_confirmed INTEGER NOT NULL DEFAULT 0,
    freeze_override_reason TEXT,
    last_synced_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%S', 'now', 'localtime')),
    created_by TEXT,
    updated_by TEXT,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%S', 'now', 'localtime')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%S', 'now', 'localtime')),
    deleted_at TEXT,
    deleted_by TEXT
);

CREATE INDEX IF NOT EXISTS idx_scw_deleted_at ON shipment_clearance_workflows(deleted_at);

CREATE TABLE IF NOT EXISTS shipment_clearance_activities (
    id TEXT PRIMARY KEY NOT NULL,
    workflow_id TEXT NOT NULL REFERENCES shipment_clearance_workflows(id) ON DELETE CASCADE,
    shipment_id TEXT NOT NULL REFERENCES shipments(id) ON DELETE CASCADE,
    milestone_key TEXT NOT NULL,
    activity_code TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING', 'IN_PROGRESS', 'COMPLETED', 'OPTIONAL', 'BLOCKED')),
    is_status_pinned INTEGER NOT NULL DEFAULT 0,
    blocker_reason TEXT,
    notes TEXT,
    completed_at TEXT,
    completed_by TEXT,
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%S', 'now', 'localtime')),
    updated_by TEXT,
    deleted_at TEXT,
    deleted_by TEXT
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_sca_active_workflow_activity
ON shipment_clearance_activities(workflow_id, activity_code)
WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_sca_shipment_id ON shipment_clearance_activities(shipment_id);
CREATE INDEX IF NOT EXISTS idx_sca_deleted_at ON shipment_clearance_activities(deleted_at);

-- 5. FK Delete Protection triggers for boe_details -> shipments.boe_id and boe_attachments.boe_id
CREATE TRIGGER IF NOT EXISTS trg_prevent_delete_boe_detail_with_shipments
BEFORE DELETE ON boe_details
FOR EACH ROW
WHEN (SELECT COUNT(*) FROM shipments WHERE boe_id = OLD.id) > 0
BEGIN
    SELECT RAISE(ABORT, 'FOREIGN KEY RESTRICTION: cannot delete BOE details while referencing shipments exist');
END;

CREATE TRIGGER IF NOT EXISTS trg_prevent_delete_boe_detail_with_attachments
BEFORE DELETE ON boe_details
FOR EACH ROW
WHEN (SELECT COUNT(*) FROM boe_attachments WHERE boe_id = OLD.id) > 0
BEGIN
    SELECT RAISE(ABORT, 'FOREIGN KEY RESTRICTION: cannot delete BOE details while referencing attachments exist');
END;
