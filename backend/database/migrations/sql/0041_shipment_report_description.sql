-- Migration 0041: Add nullable report_description label to shipments for Monthly Import Report
ALTER TABLE shipments ADD COLUMN report_description TEXT;
