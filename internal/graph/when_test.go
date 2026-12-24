package graph

import (
	"testing"
	"time"
)

func TestEventTimeStringUsesLocalTime(t *testing.T) {
	utc := func(s string) DateTimeTimeZone { return DateTimeTimeZone{DateTime: s, TimeZone: "UTC"} }
	tests := []struct {
		name string
		zone int
		ev   Event
		want string
	}{
		{"same day", 2, Event{Start: utc("2026-02-02T09:00:00"), End: utc("2026-02-02T09:30:00")}, "Mon 02 Feb 2026 11:00-11:30"},
		{"day changes with the zone", -5, Event{Start: utc("2026-02-03T02:00:00"), End: utc("2026-02-03T03:00:00")}, "Mon 02 Feb 2026 21:00-22:00"},
		{"all day west of UTC", -5, Event{IsAllDay: true, Start: utc("2026-02-02T00:00:00"), End: utc("2026-02-03T00:00:00")}, "Mon 02 Feb 2026 (all day)"},
		{"several days", 2, Event{IsAllDay: true, Start: utc("2026-02-02T00:00:00"), End: utc("2026-02-05T00:00:00")}, "Mon 02 Feb 2026 - Wed 04 Feb 2026 (all day)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := eventTimeString(&tt.ev, time.FixedZone("test", tt.zone*3600)); got != tt.want {
				t.Errorf("eventTimeString = %q, want %q", got, tt.want)
			}
		})
	}
}
