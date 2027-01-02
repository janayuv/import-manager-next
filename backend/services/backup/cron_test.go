package backup_test

import (
	"testing"
	"time"

	"github.com/janayuv/import-manager-next/backend/services/backup"
)

func TestCronNextRunAndTimezoneEvaluation(t *testing.T) {
	// 2026-11-29 01:00:00 UTC == 2026-11-29 06:30:00 IST (Asia/Kolkata)
	base := time.Date(2026, 11, 29, 1, 0, 0, 0, time.UTC)

	// 1. Daily at 02:00 UTC -> same day 02:00 UTC
	nextUTC, err := backup.NextRunAfter("0 2 * * *", "UTC", base)
	if err != nil {
		t.Fatalf("NextRunAfter UTC failed: %v", err)
	}
	wantUTC := time.Date(2026, 11, 29, 2, 0, 0, 0, time.UTC)
	if !nextUTC.Equal(wantUTC) {
		t.Fatalf("expected %v, got %v", wantUTC, nextUTC)
	}

	// 2. Daily at 02:00 Asia/Kolkata -> since it's already 06:30 IST, next is 2026-11-30 02:00 IST (2026-11-29 20:30 UTC)
	nextIST, err := backup.NextRunAfter("0 2 * * *", "Asia/Kolkata", base)
	if err != nil {
		t.Fatalf("NextRunAfter IST failed: %v", err)
	}
	wantIST := time.Date(2026, 11, 29, 20, 30, 0, 0, time.UTC)
	if !nextIST.Equal(wantIST) {
		t.Fatalf("expected %v, got %v", wantIST, nextIST)
	}

	// 3. Every 6 hours (0 */6 * * *) in UTC after 01:00 -> 06:00 UTC
	next6h, err := backup.NextRunAfter("0 */6 * * *", "UTC", base)
	if err != nil {
		t.Fatalf("NextRunAfter */6 failed: %v", err)
	}
	want6h := time.Date(2026, 11, 29, 6, 0, 0, 0, time.UTC)
	if !next6h.Equal(want6h) {
		t.Fatalf("expected %v, got %v", want6h, next6h)
	}

	// 4. Weekly Sunday (0 2 * * 0) — 2026-11-29 is Sunday, so at 01:00 UTC next is 02:00 UTC same day
	if base.Weekday() != time.Sunday {
		t.Fatalf("test assumption: expected Sunday, got %v", base.Weekday())
	}
	nextWeekly, err := backup.NextRunAfter("0 2 * * 0", "UTC", base)
	if err != nil {
		t.Fatalf("NextRunAfter weekly failed: %v", err)
	}
	if !nextWeekly.Equal(wantUTC) {
		t.Fatalf("expected %v, got %v", wantUTC, nextWeekly)
	}

	// 5. Monthly 1st at 02:00 (0 2 1 * *) -> 2026-12-01 02:00 UTC
	nextMonthly, err := backup.NextRunAfter("0 2 1 * *", "UTC", base)
	if err != nil {
		t.Fatalf("NextRunAfter monthly failed: %v", err)
	}
	wantMonthly := time.Date(2026, 12, 1, 2, 0, 0, 0, time.UTC)
	if !nextMonthly.Equal(wantMonthly) {
		t.Fatalf("expected %v, got %v", wantMonthly, nextMonthly)
	}

	// 6. Invalid cron and invalid timezone are rejected
	if err := backup.ValidateCronAndTimezone("invalid cron", "UTC"); err == nil {
		t.Fatal("expected error for invalid cron expression")
	}
	if err := backup.ValidateCronAndTimezone("0 2 * * *", "Mars/Olympus"); err == nil {
		t.Fatal("expected error for invalid timezone")
	}
}

func TestCronLegacyAndCommonTimezones(t *testing.T) {
	base := time.Date(2026, 11, 29, 1, 0, 0, 0, time.UTC)
	wantIST := time.Date(2026, 11, 29, 20, 30, 0, 0, time.UTC)

	if err := backup.ValidateCronAndTimezone("0 2 * * *", "Asia/Calcutta"); err != nil {
		t.Fatalf("ValidateCronAndTimezone Asia/Calcutta failed: %v", err)
	}
	nextCalcutta, err := backup.NextRunAfter("0 2 * * *", "Asia/Calcutta", base)
	if err != nil {
		t.Fatalf("NextRunAfter Asia/Calcutta failed: %v", err)
	}
	if !nextCalcutta.Equal(wantIST) {
		t.Fatalf("Asia/Calcutta expected %v, got %v", wantIST, nextCalcutta)
	}

	for _, tz := range []string{"Asia/Kolkata", "Asia/Dubai", "America/New_York"} {
		if err := backup.ValidateCronAndTimezone("0 2 * * *", tz); err != nil {
			t.Fatalf("ValidateCronAndTimezone %s failed: %v", tz, err)
		}
		if _, err := backup.NextRunAfter("0 2 * * *", tz, base); err != nil {
			t.Fatalf("NextRunAfter %s failed: %v", tz, err)
		}
	}
}
