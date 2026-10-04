package main

import (
	"testing"
	"time"
)

func TestNewMailAlerts(t *testing.T) {
	seen := map[string]bool{}
	msgs := []apiMessage{
		{ID: "m1", FromName: "Alice", Subject: "One"},
		{ID: "m2", FromName: "Bob", Subject: "Two"},
	}

	// Priming pass marks everything without alerting.
	alerts := newMailAlerts(seen, msgs, false)
	if len(alerts) != 0 {
		t.Fatalf("prime alerts = %+v", alerts)
	}
	if !seen["m1"] || !seen["m2"] {
		t.Fatalf("seen = %v", seen)
	}

	// The same messages do not alert twice.
	if alerts := newMailAlerts(seen, msgs, true); len(alerts) != 0 {
		t.Fatalf("repeat alerts = %+v", alerts)
	}

	// A new message alerts once.
	msgs = append(msgs, apiMessage{ID: "m3", From: "carol@example.com", Subject: "Three"})
	alerts = newMailAlerts(seen, msgs, true)
	if len(alerts) != 1 || alerts[0].ID != "m3" {
		t.Fatalf("alerts = %+v", alerts)
	}
	if alerts := newMailAlerts(seen, msgs, true); len(alerts) != 0 {
		t.Fatalf("second pass alerts = %+v", alerts)
	}

	// Empty ids are ignored.
	if alerts := newMailAlerts(seen, []apiMessage{{ID: ""}}, true); len(alerts) != 0 {
		t.Fatalf("empty id alerts = %+v", alerts)
	}
}

func TestCalendarAlerts(t *testing.T) {
	now := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)
	events := []apiEvent{
		{ID: "e1", Subject: "Soon", Start: now.Add(5 * time.Minute).Format(time.RFC3339)},
		{ID: "e2", Subject: "Later", Start: now.Add(90 * time.Minute).Format(time.RFC3339)},
		{ID: "e3", Subject: "Past", Start: now.Add(-10 * time.Minute).Format(time.RFC3339)},
		{ID: "e4", Subject: "All day", Start: now.Add(3 * time.Minute).Format(time.RFC3339), AllDay: true},
		{ID: "e5", Subject: "Bad start", Start: "not-a-date"},
	}

	seen := map[string]bool{}
	alerts := calendarAlerts(seen, events, now, 15)
	if len(alerts) != 1 || alerts[0].ID != "e1" {
		t.Fatalf("alerts = %+v", alerts)
	}
	// Deduplicated across ticks.
	if again := calendarAlerts(seen, events, now, 15); len(again) != 0 {
		t.Fatalf("repeat alerts = %+v", again)
	}
	// A moved event alerts again (different key).
	events[0].Start = now.Add(6 * time.Minute).Format(time.RFC3339)
	if moved := calendarAlerts(seen, events, now, 15); len(moved) != 1 {
		t.Fatalf("moved alerts = %+v", moved)
	}
}

func TestNotificationFor(t *testing.T) {
	title, body := notificationFor(apiMessage{FromName: "Alice", From: "a@x.com", Subject: "Hi", Preview: "text"}, false)
	if title != "Alice" || body != "Hi" {
		t.Fatalf("title=%q body=%q", title, body)
	}
	title, body = notificationFor(apiMessage{From: "b@x.com", Preview: "text"}, true)
	if title != "b@x.com" || body != "(no subject)\ntext" {
		t.Fatalf("title=%q body=%q", title, body)
	}
	title, _ = notificationFor(apiMessage{}, false)
	if title != "New message" {
		t.Fatalf("title=%q", title)
	}
}
