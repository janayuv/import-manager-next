-- Migration 0045: Enforce at most one active boe_calculations row per shipment_id.
-- Re-points attachments from older duplicate active calculations to the surviving row,
-- soft-deletes duplicates, and creates a partial unique index on (shipment_id) WHERE deleted_at IS NULL.

-- Step 1: Re-point any boe_attachments referencing duplicate active calculations to the surviving row per shipment_id.
UPDATE boe_attachments
SET boe_calculation_id = (
    SELECT b2.id
    FROM boe_calculations b_old
    JOIN boe_calculations b2
      ON b2.shipment_id = b_old.shipment_id
     AND b2.deleted_at IS NULL
    WHERE b_old.id = boe_attachments.boe_calculation_id
    ORDER BY
        CASE WHEN b2.status IN ('Reconciled', 'Closed') THEN 0 ELSE 1 END ASC,
        CASE WHEN COALESCE(TRIM(b2.boe_id), '') != '' THEN 0 ELSE 1 END ASC,
        b2.created_at DESC,
        b2.id DESC
    LIMIT 1
)
WHERE boe_calculation_id IS NOT NULL
  AND boe_calculation_id IN (
      SELECT bc.id
      FROM boe_calculations bc
      WHERE bc.deleted_at IS NULL
        AND bc.id != (
            SELECT b2.id
            FROM boe_calculations b2
            WHERE b2.shipment_id = bc.shipment_id
              AND b2.deleted_at IS NULL
            ORDER BY
                CASE WHEN b2.status IN ('Reconciled', 'Closed') THEN 0 ELSE 1 END ASC,
                CASE WHEN COALESCE(TRIM(b2.boe_id), '') != '' THEN 0 ELSE 1 END ASC,
                b2.created_at DESC,
                b2.id DESC
            LIMIT 1
        )
  );

-- Step 2: Soft-delete duplicate active boe_calculations rows, keeping one canonical row per shipment_id.
UPDATE boe_calculations
SET deleted_at = DATETIME('now'),
    deleted_by = 'migration_0045_dedup'
WHERE deleted_at IS NULL
  AND id != (
      SELECT b2.id
      FROM boe_calculations b2
      WHERE b2.shipment_id = boe_calculations.shipment_id
        AND b2.deleted_at IS NULL
      ORDER BY
          CASE WHEN b2.status IN ('Reconciled', 'Closed') THEN 0 ELSE 1 END ASC,
          CASE WHEN COALESCE(TRIM(b2.boe_id), '') != '' THEN 0 ELSE 1 END ASC,
          b2.created_at DESC,
          b2.id DESC
      LIMIT 1
  );

-- Step 3: Enforce 1 active calculation per shipment_id.
CREATE UNIQUE INDEX IF NOT EXISTS idx_boe_calculations_active_shipment
ON boe_calculations(shipment_id)
WHERE deleted_at IS NULL;
