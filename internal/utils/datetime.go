package utils

import (
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

// DefaultDateFormat is the fallback date layout used by FormatRelativeTime.
const DefaultDateFormat = "Jan 02, 2006"

// ParsePgTimestamptz converts a pgtype.Timestamptz into a UTC *time.Time (nil if invalid).
func ParsePgTimestamptz(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	utcTime := t.Time.UTC()
	return &utcTime
}

// FormatISO8601 formats a pgtype.Timestamptz into an RFC3339 string.
func FormatISO8601(t pgtype.Timestamptz) string {
	parsed := ParsePgTimestamptz(t)
	if parsed == nil {
		return ""
	}
	return parsed.Format(time.RFC3339)
}

// FormatRelativeTime formats a pgtype.Timestamptz into a human-friendly relative string.
func FormatRelativeTime(t pgtype.Timestamptz, dateFormat ...string) string {
	parsed := ParsePgTimestamptz(t)
	if parsed == nil {
		return ""
	}

	layout := DefaultDateFormat
	if len(dateFormat) > 0 && dateFormat[0] != "" {
		layout = dateFormat[0]
	}

	now := time.Now().UTC()
	dt := *parsed
	diff := now.Sub(dt)
	seconds := int(diff.Seconds())

	if seconds < 0 {
		return dt.Format(layout)
	}
	if seconds < 60 {
		return "Just now"
	}

	minutes := seconds / 60
	if minutes < 60 {
		if minutes == 1 {
			return "1 minute ago"
		}
		return fmt.Sprintf("%d minutes ago", minutes)
	}

	hours := seconds / 3600
	if hours < 24 {
		if hours == 1 {
			return "1 hour ago"
		}
		return fmt.Sprintf("%d hours ago", hours)
	}

	nowDate := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	dtDate := time.Date(dt.Year(), dt.Month(), dt.Day(), 0, 0, 0, 0, time.UTC)
	days := int(nowDate.Sub(dtDate).Hours() / 24)

	if days == 0 {
		return "Today"
	}
	if days == 1 {
		return "1 day ago"
	}
	if days <= 3 {
		return fmt.Sprintf("%d days ago", days)
	}

	return dt.Format(layout)
}
