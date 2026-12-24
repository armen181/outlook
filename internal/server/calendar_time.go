package server

import (
	"slices"
	"time"
)

const dateOnly = "2006-01-02"

func parseEventTime(s string) (time.Time, bool) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, true
	}
	t, err := time.ParseInLocation(dateOnly, s, time.Local)
	return t, err == nil
}

// overlaps reports whether the event takes place at least partly inside
// [from, to). Events without a readable start are always kept.
func (e calendarEventDTO) overlaps(from, to time.Time) bool {
	start, ok := parseEventTime(e.Start)
	if !ok {
		return true
	}
	end, ok := parseEventTime(e.End)
	if !ok || !end.After(start) {
		return !start.Before(from) && start.Before(to)
	}
	return start.Before(to) && end.After(from)
}

// filterEventsByRange returns the events that overlap [from, to) by start.
func filterEventsByRange(events []calendarEventDTO, from, to time.Time) []calendarEventDTO {
	out := make([]calendarEventDTO, 0, len(events))
	for _, ev := range events {
		if ev.overlaps(from, to) {
			out = append(out, ev)
		}
	}
	slices.SortStableFunc(out, func(a, b calendarEventDTO) int {
		x, _ := parseEventTime(a.Start)
		y, _ := parseEventTime(b.Start)
		return x.Compare(y)
	})
	return out
}
