package apptime

import (
	"testing"
	"time"
)

func TestFormatDatetimeLocalUsesEasternTime(t *testing.T) {
	utc := time.Date(2026, 5, 12, 7, 50, 0, 0, time.UTC)

	if got := FormatDatetimeLocal(utc); got != "2026-05-12T03:50" {
		t.Fatalf("FormatDatetimeLocal() = %q, want Eastern local time", got)
	}
}

func TestEasternLocationObservesDaylightSavingTime(t *testing.T) {
	loc := EasternLocation()
	if loc.String() != "America/New_York" {
		t.Fatalf("EasternLocation() = %q, want America/New_York", loc)
	}

	tests := []struct {
		name     string
		at       time.Time
		wantZone string
		wantOff  int
	}{
		{"winter", time.Date(2026, time.January, 15, 12, 0, 0, 0, time.UTC), "EST", -5 * 60 * 60},
		{"summer", time.Date(2026, time.July, 15, 12, 0, 0, 0, time.UTC), "EDT", -4 * 60 * 60},
		{"before spring forward", time.Date(2026, time.March, 8, 6, 59, 0, 0, time.UTC), "EST", -5 * 60 * 60},
		{"after spring forward", time.Date(2026, time.March, 8, 7, 0, 0, 0, time.UTC), "EDT", -4 * 60 * 60},
		{"before fall back", time.Date(2026, time.November, 1, 5, 59, 0, 0, time.UTC), "EDT", -4 * 60 * 60},
		{"after fall back", time.Date(2026, time.November, 1, 6, 0, 0, 0, time.UTC), "EST", -5 * 60 * 60},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			name, offset := tt.at.In(loc).Zone()
			if name != tt.wantZone || offset != tt.wantOff {
				t.Fatalf("zone = %s %d, want %s %d", name, offset, tt.wantZone, tt.wantOff)
			}
		})
	}
}

func TestYearBoundsFollowEasternMidnight(t *testing.T) {
	start, end := YearBounds(2026)

	if got := start.UTC().Format(time.RFC3339); got != "2026-01-01T05:00:00Z" {
		t.Fatalf("start = %s, want 2026-01-01T05:00:00Z", got)
	}
	if got := end.UTC().Format(time.RFC3339); got != "2027-01-01T05:00:00Z" {
		t.Fatalf("end = %s, want 2027-01-01T05:00:00Z", got)
	}
}

func TestParseDatetimeLocalUsesEasternTime(t *testing.T) {
	got, err := ParseDatetimeLocal("2026-05-12T03:50")
	if err != nil {
		t.Fatal(err)
	}

	name, offset := got.Zone()
	if name != "EDT" || offset != -4*60*60 {
		t.Fatalf("parsed zone = %s %d, want EDT -14400", name, offset)
	}
	if got.UTC().Format(time.RFC3339) != "2026-05-12T07:50:00Z" {
		t.Fatalf("parsed UTC = %s, want 2026-05-12T07:50:00Z", got.UTC().Format(time.RFC3339))
	}
}
