package utils

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

func TestDateTimeFormatters(t *testing.T) {
	if got := FormatISO8601(pgtype.Timestamptz{Valid: false}); got != "" {
		t.Errorf("expected empty string for invalid timestamp, got %q", got)
	}

	now := time.Now().UTC()
	ts := pgtype.Timestamptz{Time: now, Valid: true}
	if got := FormatISO8601(ts); got != now.Format(time.RFC3339) {
		t.Errorf("unexpected ISO8601: got %q want %q", got, now.Format(time.RFC3339))
	}

	if got := FormatRelativeTime(pgtype.Timestamptz{Time: now.Add(-10 * time.Second), Valid: true}); got != "Just now" {
		t.Errorf("expected 'Just now', got %q", got)
	}
	if got := FormatRelativeTime(pgtype.Timestamptz{Time: now.Add(-5 * time.Minute), Valid: true}); got != "5 minutes ago" {
		t.Errorf("expected '5 minutes ago', got %q", got)
	}
	if got := FormatRelativeTime(pgtype.Timestamptz{Time: now.Add(-2 * time.Hour), Valid: true}); got != "2 hours ago" {
		t.Errorf("expected '2 hours ago', got %q", got)
	}
}
