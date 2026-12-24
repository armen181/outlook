package graph

import (
	"fmt"
	"strings"
	"time"
)

const dayFormat = "Mon 02 Jan 2006"

// EventTimeString renders an event range for display, in local time.
func EventTimeString(ev *Event) string { return eventTimeString(ev, time.Local) }

func eventTimeString(ev *Event, zone *time.Location) string {
	start, end := ev.Start.Time(), ev.End.Time()
	if start.IsZero() {
		return ""
	}
	if ev.IsAllDay {
		first, last := AllDayDate(start), AllDayDate(end).AddDate(0, 0, -1)
		if last.After(first) {
			return first.Format(dayFormat) + " - " + last.Format(dayFormat) + " (all day)"
		}
		return first.Format(dayFormat) + " (all day)"
	}
	start, end = start.In(zone), end.In(zone)
	if start.Year() == end.Year() && start.YearDay() == end.YearDay() {
		return start.Format("Mon 02 Jan 2006 15:04") + "-" + end.Format("15:04")
	}
	return start.Format("Mon 02 Jan 2006 15:04") + " - " + end.Format("Mon 02 Jan 2006 15:04")
}

// AllDayDate returns the calendar day an all-day boundary stands for. All-day
// events have no time zone: midnight is the day itself, whatever zone it is
// labelled with. Anything else is a local time that was converted to UTC.
func AllDayDate(t time.Time) time.Time {
	if t = t.UTC(); t.Hour() != 0 || t.Minute() != 0 {
		t = t.In(time.Local)
	}
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// AllDayStart is midnight of t's local day, as Graph requires for all-day
// events (start and end at midnight, in the same time zone).
func AllDayStart(t time.Time) DateTimeTimeZone {
	t = t.In(time.Local)
	return NewDateTimeTimeZone(time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC))
}

// AllDayEnd turns the last day chosen by the user (inclusive) into the
// exclusive end Graph stores.
func AllDayEnd(last time.Time) DateTimeTimeZone {
	return AllDayStart(last.In(time.Local).AddDate(0, 0, 1))
}

// Required makes a list of required attendees. It is never nil: an empty list
// removes all attendees from an event, null is refused.
func Required(addresses []string) []Attendee {
	attendees := make([]Attendee, 0, len(addresses))
	for _, addr := range addresses {
		if addr = strings.TrimSpace(addr); addr != "" {
			attendees = append(attendees, Attendee{EmailAddress: EmailAddress{Address: addr}, Type: "required"})
		}
	}
	return attendees
}

// ParseWhen parses user-friendly date/time input into a local time.
// Accepted: RFC3339, "2006-01-02 15:04", "2006-01-02T15:04", "2006-01-02 15:04:05",
// "2006-01-02", "15:04" (today).
func ParseWhen(s string, now time.Time) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, fmt.Errorf("empty date/time")
	}
	layouts := []string{
		time.RFC3339,
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02T15:04",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t, nil
		}
	}
	for _, layout := range []string{"15:04:05", "15:04"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.Local), nil
		}
	}
	return time.Time{}, fmt.Errorf("cannot parse %q (try 2026-01-31 14:00 or 14:00)", s)
}
