package market

import (
	"testing"
	"time"
)

func TestMarketOpenAt(t *testing.T) {
	tests := []struct {
		name string
		time time.Time
		open bool
	}{
		{"Saturday opening", time.Date(2026, time.November, 21, 9, 0, 0, 0, tehranLocation), true},
		{"UTC instant at Saturday opening", time.Date(2026, time.November, 21, 5, 30, 0, 0, time.UTC), true},
		{"Wednesday before close", time.Date(2026, time.November, 25, 12, 29, 59, 0, tehranLocation), true},
		{"before opening", time.Date(2026, time.November, 21, 8, 59, 59, 0, tehranLocation), false},
		{"at closing", time.Date(2026, time.November, 21, 12, 30, 0, 0, tehranLocation), false},
		{"Thursday", time.Date(2026, time.November, 26, 10, 0, 0, 0, tehranLocation), false},
		{"Friday", time.Date(2026, time.November, 27, 10, 0, 0, 0, tehranLocation), false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := MarketOpenAt(tt.time); got != tt.open {
				t.Errorf("MarketOpenAt(%s) = %t, want %t", tt.time, got, tt.open)
			}
		})
	}
}

func TestToTehranTimestampPreservesInstant(t *testing.T) {
	utc := time.Date(2026, time.December, 1, 9, 15, 0, 123, time.UTC)
	got := toTehranTimestamp(&utc)
	if got == nil {
		t.Fatal("converted timestamp is nil")
	}
	if got.Location().String() != tehranTimezone || got.Format(time.RFC3339Nano) != "2026-12-01T12:45:00+03:30" {
		t.Fatalf("converted timestamp = %s (%s), want Tehran +03:30", got.Format(time.RFC3339Nano), got.Location())
	}
	if !got.Equal(utc) {
		t.Fatalf("instant changed: got %s, original %s", got, utc)
	}
	if toTehranTimestamp(nil) != nil {
		t.Fatal("nil timestamp should remain nil")
	}
	berlin := time.Date(2026, time.December, 1, 10, 15, 0, 0, time.FixedZone("Berlin", 3600))
	converted := toTehranTimestamp(&berlin)
	if converted.Format(time.RFC3339) != "2026-12-01T13:45:00+03:30" || !converted.Equal(berlin) {
		t.Fatalf("Berlin timestamp conversion = %s", converted.Format(time.RFC3339))
	}
}

func TestTehranDateUsesTehranCalendarAcrossMidnight(t *testing.T) {
	utcBefore := time.Date(2026, time.November, 30, 20, 29, 59, 0, time.UTC)
	utcAfter := time.Date(2026, time.November, 30, 20, 30, 0, 0, time.UTC)
	before := tehranDate(utcBefore)
	after := tehranDate(utcAfter)
	if before.Format("2006-01-02") != "2026-11-30" {
		t.Fatalf("Tehran date before midnight = %s, want 2026-11-30", before.Format("2006-01-02"))
	}
	if after.Format("2006-01-02") != "2026-12-01" {
		t.Fatalf("Tehran date after midnight = %s, want 2026-12-01", after.Format("2006-01-02"))
	}
	if before.Location() != tehranLocation || after.Location() != tehranLocation {
		t.Fatal("tehranDate must return a date located in Asia/Tehran")
	}
}
