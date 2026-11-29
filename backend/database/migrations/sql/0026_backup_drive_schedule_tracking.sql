-- Migration 0026: Track scheduled backup ownership, Google Drive cloud sync status, and schedule execution health.

ALTER TABLE backups ADD COLUMN schedule_id INTEGER;
ALTER TABLE backups ADD COLUMN cloud_file_id TEXT DEFAULT '';
ALTER TABLE backups ADD COLUMN cloud_status TEXT DEFAULT '';
ALTER TABLE backups ADD COLUMN cloud_error TEXT DEFAULT '';

ALTER TABLE backup_schedules ADD COLUMN last_status TEXT DEFAULT '';
ALTER TABLE backup_schedules ADD COLUMN last_error TEXT DEFAULT '';
ALTER TABLE backup_schedules ADD COLUMN consecutive_failures INTEGER NOT NULL DEFAULT 0;

CREATE INDEX IF NOT EXISTS idx_backups_schedule_id ON backups(schedule_id);
