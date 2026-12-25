-- Migration 0042: Add nullable tri-state payment_report_excluded flag on shipments
-- NULL = inherit category rule, 1 = manually excluded, 0 = manually included override
ALTER TABLE shipments ADD COLUMN payment_report_excluded INTEGER CHECK (payment_report_excluded IS NULL OR payment_report_excluded IN (0, 1));
