package backup

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
)

type cronSpec struct {
	minutes    [60]bool
	hours      [24]bool
	days       [32]bool // 1..31
	months     [13]bool // 1..12
	weekdays   [7]bool  // 0..6 (Sunday=0)
	domWild    bool
	dowWild    bool
}

// ValidateCronAndTimezone validates a 5-field cron expression (or preset alias) and IANA time zone.
func ValidateCronAndTimezone(cronExpr, timeZone string) error {
	if _, err := loadLocationOrUTC(timeZone); err != nil {
		return err
	}
	_, err := parseCronSpec(cronExpr)
	return err
}

// NextRunAfter computes the next UTC execution timestamp strictly after `after` according to cronExpr and timeZone.
func NextRunAfter(cronExpr, timeZone string, after time.Time) (time.Time, error) {
	loc, err := loadLocationOrUTC(timeZone)
	if err != nil {
		return time.Time{}, err
	}
	spec, err := parseCronSpec(cronExpr)
	if err != nil {
		return time.Time{}, err
	}

	// Start checking from the next whole minute in the target timezone.
	cur := after.In(loc).Truncate(time.Minute).Add(time.Minute)
	limit := cur.AddDate(4, 0, 0)

	for cur.Before(limit) {
		if !spec.months[int(cur.Month())] {
			// Jump to the 1st of the next month at 00:00.
			cur = time.Date(cur.Year(), cur.Month()+1, 1, 0, 0, 0, 0, loc)
			continue
		}
		if !spec.dayMatches(cur.Day(), int(cur.Weekday())) {
			// Jump to the start of the next day at 00:00.
			cur = time.Date(cur.Year(), cur.Month(), cur.Day()+1, 0, 0, 0, 0, loc)
			continue
		}
		if !spec.hours[cur.Hour()] {
			// Jump to the start of the next hour.
			cur = time.Date(cur.Year(), cur.Month(), cur.Day(), cur.Hour()+1, 0, 0, 0, loc)
			continue
		}
		if !spec.minutes[cur.Minute()] {
			cur = cur.Add(time.Minute)
			continue
		}
		return cur.UTC(), nil
	}

	return time.Time{}, fmt.Errorf("cron expression %q has no matching run within 4 years", cronExpr)
}

func loadLocationOrUTC(timeZone string) (*time.Location, error) {
	tz := strings.TrimSpace(timeZone)
	if tz == "" || strings.EqualFold(tz, "UTC") {
		return time.UTC, nil
	}
	if strings.EqualFold(tz, "Local") {
		return time.Local, nil
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return nil, fmt.Errorf("invalid time zone %q: %w", tz, err)
	}
	return loc, nil
}

func normalizeCronAlias(expr string) string {
	trimmed := strings.TrimSpace(expr)
	switch strings.ToLower(trimmed) {
	case "@hourly", "hourly":
		return "0 * * * *"
	case "@daily", "@midnight", "daily":
		return "0 2 * * *"
	case "@weekly", "weekly":
		return "0 2 * * 0"
	case "@monthly", "monthly":
		return "0 2 1 * *"
	default:
		return trimmed
	}
}

func parseCronSpec(expr string) (cronSpec, error) {
	var spec cronSpec
	normalized := normalizeCronAlias(expr)
	fields := strings.Fields(normalized)
	if len(fields) != 5 {
		return spec, fmt.Errorf("cron expression %q must have 5 fields (minute hour day month weekday)", expr)
	}

	if err := parseField(fields[0], 0, 59, false, spec.minutes[:]); err != nil {
		return spec, fmt.Errorf("invalid minute field %q: %w", fields[0], err)
	}
	if err := parseField(fields[1], 0, 23, false, spec.hours[:]); err != nil {
		return spec, fmt.Errorf("invalid hour field %q: %w", fields[1], err)
	}
	spec.domWild = fields[2] == "*"
	if err := parseField(fields[2], 1, 31, false, spec.days[:]); err != nil {
		return spec, fmt.Errorf("invalid day-of-month field %q: %w", fields[2], err)
	}
	if err := parseField(fields[3], 1, 12, false, spec.months[:]); err != nil {
		return spec, fmt.Errorf("invalid month field %q: %w", fields[3], err)
	}
	spec.dowWild = fields[4] == "*"
	if err := parseField(fields[4], 0, 6, true, spec.weekdays[:]); err != nil {
		return spec, fmt.Errorf("invalid weekday field %q: %w", fields[4], err)
	}
	return spec, nil
}

func (s cronSpec) dayMatches(dom int, dow int) bool {
	domMatch := s.days[dom]
	dowMatch := s.weekdays[dow]
	// Standard Vixie cron semantics: if both DOM and DOW are restricted, match either; otherwise match both.
	if !s.domWild && !s.dowWild {
		return domMatch || dowMatch
	}
	return domMatch && dowMatch
}

func parseField(field string, minVal, maxVal int, wrapSunday bool, dst []bool) error {
	parts := strings.Split(field, ",")
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			return fmt.Errorf("empty token")
		}
		step := 1
		rangeExpr := part
		if strings.Contains(part, "/") {
			halves := strings.Split(part, "/")
			if len(halves) != 2 {
				return fmt.Errorf("invalid step syntax %q", part)
			}
			rangeExpr = halves[0]
			parsedStep, err := strconv.Atoi(halves[1])
			if err != nil || parsedStep <= 0 {
				return fmt.Errorf("invalid step %q", halves[1])
			}
			step = parsedStep
		}

		start, end := minVal, maxVal
		if rangeExpr != "*" {
			if strings.Contains(rangeExpr, "-") {
				bounds := strings.Split(rangeExpr, "-")
				if len(bounds) != 2 {
					return fmt.Errorf("invalid range %q", rangeExpr)
				}
				lo, err1 := parseCronNum(bounds[0], minVal, maxVal, wrapSunday)
				hi, err2 := parseCronNum(bounds[1], minVal, maxVal, wrapSunday)
				if err1 != nil || err2 != nil {
					return fmt.Errorf("invalid range bounds %q", rangeExpr)
				}
				if lo > hi {
					return fmt.Errorf("range start %d > end %d", lo, hi)
				}
				start, end = lo, hi
			} else {
				val, err := parseCronNum(rangeExpr, minVal, maxVal, wrapSunday)
				if err != nil {
					return err
				}
				start = val
				if strings.Contains(part, "/") {
					end = maxVal
				} else {
					end = val
				}
			}
		}

		for v := start; v <= end; v += step {
			idx := v
			if wrapSunday && idx == 7 {
				idx = 0
			}
			if idx < minVal || idx > maxVal {
				return fmt.Errorf("value %d out of range [%d..%d]", idx, minVal, maxVal)
			}
			dst[idx] = true
		}
	}
	return nil
}

func parseCronNum(raw string, minVal, maxVal int, wrapSunday bool) (int, error) {
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0, fmt.Errorf("invalid number %q", raw)
	}
	if wrapSunday && v == 7 {
		return 0, nil
	}
	if v < minVal || v > maxVal {
		return 0, fmt.Errorf("value %d out of range [%d..%d]", v, minVal, maxVal)
	}
	return v, nil
}
