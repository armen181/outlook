package main

import (
	"encoding/json"
	"testing"
)

// These tests run five hours west of UTC, see TestMain.
func TestAllDayEventDates(t *testing.T) {
	tests := []struct {
		name       string
		run        func() error
		start, end string
	}{
		{"new, one day", func() error {
			return cmdEventNew([]string{"--subject", "Fair", "--all-day", "--start", "2026-02-02"})
		}, "2026-02-02T00:00:00", "2026-02-03T00:00:00"},
		{"new, last day is included", func() error {
			return cmdEventNew([]string{"--subject", "Fair", "--all-day", "--start", "2026-02-02", "--end", "2026-02-04"})
		}, "2026-02-02T00:00:00", "2026-02-05T00:00:00"},
		{"new, first and last day are the same", func() error {
			return cmdEventNew([]string{"--subject", "Fair", "--all-day", "--start", "2026-02-02", "--end", "2026-02-02"})
		}, "2026-02-02T00:00:00", "2026-02-03T00:00:00"},
		{"update", func() error {
			return cmdEventUpdate([]string{"ev1", "--all-day", "--start", "2026-02-02", "--end", "2026-02-04"})
		}, "2026-02-02T00:00:00", "2026-02-05T00:00:00"},
		{"move an all-day event", func() error {
			return cmdEventUpdate([]string{"allday1", "--start", "2026-02-02", "--end", "2026-02-04"})
		}, "2026-02-02T00:00:00", "2026-02-05T00:00:00"},
		{"move a timed event", func() error {
			return cmdEventUpdate([]string{"ev1", "--start", "2026-02-02 09:00", "--end", "2026-02-02 10:00"})
		}, "2026-02-02T14:00:00", "2026-02-02T15:00:00"},
		{"timed event", func() error {
			return cmdEventNew([]string{"--subject", "Call", "--start", "2026-02-02 09:00"})
		}, "2026-02-02T14:00:00", "2026-02-02T15:00:00"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mock := calendarTestSetup(t)
			if _, err := captureStdout(t, tt.run); err != nil {
				t.Fatal(err)
			}
			_, _, _, body := mock.request()
			var got struct {
				Start, End struct{ DateTime, TimeZone string }
			}
			if err := json.Unmarshal(body, &got); err != nil {
				t.Fatal(err)
			}
			if clip(got.Start.DateTime) != tt.start || clip(got.End.DateTime) != tt.end {
				t.Errorf("sent %s to %s, want %s to %s", got.Start.DateTime, got.End.DateTime, tt.start, tt.end)
			}
		})
	}
}

// clip removes fractions of a second.
func clip(s string) string { return s[:min(len(s), len("2006-01-02T15:04:05"))] }

func TestEventUpdateRemovesAttendees(t *testing.T) {
	mock := calendarTestSetup(t)
	if _, err := captureStdout(t, func() error { return cmdEventUpdate([]string{"ev1", "--attendees", ""}) }); err != nil {
		t.Fatal(err)
	}
	if _, _, _, body := mock.request(); string(body) != `{"attendees":[]}` {
		t.Errorf("body = %s, want an empty list", body)
	}
}
