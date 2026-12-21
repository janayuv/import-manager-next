-- Migration 0040: Enable/disable toggles for Live Tally Duplicate Check (Check 5) and Compliance & AI Firewall (Check 6)

ALTER TABLE tally_settings
    ADD COLUMN live_duplicate_check_enabled INTEGER NOT NULL DEFAULT 1
    CHECK (live_duplicate_check_enabled IN (0, 1));

ALTER TABLE tally_settings
    ADD COLUMN ai_firewall_enabled INTEGER NOT NULL DEFAULT 1
    CHECK (ai_firewall_enabled IN (0, 1));
