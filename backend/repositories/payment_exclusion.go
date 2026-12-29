package repositories

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// PaymentExcludedCategoriesSettingKey is the app_settings key storing goods categories
// auto-excluded from payment approval reports, payment candidate selection, and FEMA aging.
const PaymentExcludedCategoriesSettingKey = "monthly_import_excluded_categories"

// DefaultPaymentExcludedCategories lists goods categories excluded from payment selection by default.
var DefaultPaymentExcludedCategories = []string{
	"Sample",
	"Samples",
	"Sample Material",
	"Sample Materials",
	"FOC",
	"Free Sample",
	"Free of Charge",
}

// NormalizePaymentCategoryList trims entries, drops blanks, and deduplicates case-insensitively
// while preserving the first encountered casing.
func NormalizePaymentCategoryList(in []string) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, raw := range in {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, trimmed)
	}
	return out
}

// LoadPaymentExcludedCategories reads the configured non-payment goods categories from app_settings,
// falling back to DefaultPaymentExcludedCategories when unset or unparseable.
func LoadPaymentExcludedCategories(db *sql.DB) ([]string, error) {
	var raw string
	err := db.QueryRow(`SELECT value FROM app_settings WHERE key = ?`, PaymentExcludedCategoriesSettingKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		out := make([]string, len(DefaultPaymentExcludedCategories))
		copy(out, DefaultPaymentExcludedCategories)
		return out, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load excluded categories: %w", err)
	}
	var parsed []string
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		out := make([]string, len(DefaultPaymentExcludedCategories))
		copy(out, DefaultPaymentExcludedCategories)
		return out, nil
	}
	return NormalizePaymentCategoryList(parsed), nil
}

// BuildPaymentExcludedCategorySet returns a lowercased trimmed lookup set of excluded goods categories.
func BuildPaymentExcludedCategorySet(categories []string) map[string]bool {
	set := make(map[string]bool, len(categories))
	for _, c := range categories {
		if k := strings.ToLower(strings.TrimSpace(c)); k != "" {
			set[k] = true
		}
	}
	return set
}

// EvaluateShipmentPaymentExclusion applies the tri-state exclusion rule shared across
// Monthly Import Report, Payments candidate selection, and FEMA Aging Monitor:
//   - payment_report_excluded = 1 => manually excluded
//   - payment_report_excluded = 0 => manually included override (e.g., paid sample)
//   - payment_report_excluded IS NULL => inherit category rule from excludedCatSet
func EvaluateShipmentPaymentExclusion(goodsCategory string, paymentReportExcluded sql.NullInt64, excludedCatSet map[string]bool) (excluded bool, source string, reason string, mode string) {
	catTrimmed := strings.TrimSpace(goodsCategory)
	if paymentReportExcluded.Valid && paymentReportExcluded.Int64 == 1 {
		return true, "manual", "Manually excluded", "excluded"
	}
	if paymentReportExcluded.Valid && paymentReportExcluded.Int64 == 0 {
		return false, "", "", "included"
	}
	if excludedCatSet[strings.ToLower(catTrimmed)] {
		return true, "category", fmt.Sprintf("Category: %s", catTrimmed), "auto"
	}
	return false, "", "", "auto"
}
