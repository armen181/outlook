package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"outlookgo/internal/config"
)

var testNow = time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)

func ids(msgs []apiMessage) string {
	var out []string
	for _, m := range msgs {
		out = append(out, m.ID)
	}
	return strings.Join(out, ",")
}

func mail(id string, age time.Duration) apiMessage {
	return apiMessage{ID: id, Date: testNow.Add(-age).Format(time.RFC3339)}
}

func TestNewMailAlerts(t *testing.T) {
	var st mailState
	steps := []struct {
		name string
		msgs []apiMessage
		want string
	}{
		{"mail that was there at startup", []apiMessage{mail("m2", time.Hour), mail("m1", 2*time.Hour)}, ""},
		{"nothing changed", []apiMessage{mail("m2", time.Hour), mail("m1", 2*time.Hour)}, ""},
		{"new message", []apiMessage{mail("m3", 0), mail("m2", time.Hour)}, "m3"},
		{"same message again", []apiMessage{mail("m3", 0), mail("m2", time.Hour)}, ""},
		{"older unread mail moves up when newer mail is read", []apiMessage{mail("m1", 2*time.Hour), mail("m0", 90*24*time.Hour)}, ""},
		{"message without id", []apiMessage{{Date: testNow.Format(time.RFC3339)}}, ""},
		{"two that arrived out of order", []apiMessage{mail("m5", -2*time.Minute), mail("m4", -time.Minute)}, "m5,m4"},
	}
	for _, step := range steps {
		if got := ids(st.fresh(step.msgs, testNow)); got != step.want {
			t.Errorf("%s: alerts %q, want %q", step.name, got, step.want)
		}
	}
	var empty mailState
	empty.fresh(nil, testNow)
	if got := ids(empty.fresh([]apiMessage{mail("old", 48*time.Hour), mail("new", 0)}, testNow)); got != "new" {
		t.Errorf("first unread mail after an empty inbox: %q, want new", got)
	}
}

// fakeApp stands in for the backend and the desktop.
type fakeApp struct {
	mu       sync.Mutex // accounts are checked at the same time
	settings config.Settings
	now      time.Time
	fail     bool
	mail     map[string][]apiMessage
	events   []apiEvent
	requests []string
	shown    []string
	sounds   int
}

func (f *fakeApp) watcher() *mailWatcher {
	return newMailWatcher(watcherDeps{
		settings: func() config.Settings { return f.settings },
		accounts: func() ([]string, map[string]bool) {
			return []string{"a@x.com", "imap@y.com"}, map[string]bool{"a@x.com": true}
		},
		get: func(_ context.Context, path string, out any) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.requests = append(f.requests, path)
			if f.fail {
				return errors.New("offline")
			}
			u, _ := url.Parse(path)
			var v any = map[string]any{"messages": f.mail[u.Query().Get("account")]}
			if u.Path == "/api/calendar" {
				v = map[string]any{"events": f.events}
			}
			data, _ := json.Marshal(v)
			return json.Unmarshal(data, out)
		},
		show:  func(title, body string, _ func()) { f.shown = append(f.shown, title+"|"+body) },
		sound: func(string) { f.sounds++ },
		now:   func() time.Time { return f.now },
	})
}

func newFakeApp() *fakeApp {
	return &fakeApp{settings: config.DefaultSettings(), now: testNow, mail: map[string][]apiMessage{}}
}

func TestWatcherCoversEveryAccount(t *testing.T) {
	f := newFakeApp()
	w := f.watcher()
	w.check(context.Background())
	for _, r := range f.requests {
		if strings.HasPrefix(r, "/api/calendar") && strings.Contains(r, "imap") {
			t.Errorf("an IMAP account has no calendar: %s", r)
		}
	}
	msg := mail("n1", 0)
	msg.FromName, msg.Subject = "Bob", "Hello"
	f.mail["imap@y.com"] = []apiMessage{msg}
	w.check(context.Background())
	if len(f.shown) != 1 || !strings.HasPrefix(f.shown[0], "Bob|Hello") || !strings.Contains(f.shown[0], "imap@y.com") || f.sounds != 1 {
		t.Errorf("shown %q with %d sounds", f.shown, f.sounds)
	}
}

func TestWatcherStartedOffline(t *testing.T) {
	f := newFakeApp()
	f.fail = true
	w := f.watcher()
	w.check(context.Background())
	f.fail = false
	f.mail["a@x.com"] = []apiMessage{mail("m1", time.Hour), mail("m2", 2*time.Hour)}
	w.check(context.Background())
	if len(f.shown) != 0 {
		t.Errorf("old mail announced once the network is back: %q", f.shown)
	}
}

func TestManyMessagesAreSummarised(t *testing.T) {
	f := newFakeApp()
	w := f.watcher()
	w.check(context.Background())
	for _, id := range []string{"a", "b", "c", "d", "e"} {
		f.mail["a@x.com"] = append(f.mail["a@x.com"], mail(id, 0))
	}
	w.check(context.Background())
	if len(f.shown) != 1 || !strings.HasPrefix(f.shown[0], "5 new messages") || f.sounds != 1 {
		t.Errorf("shown %q with %d sounds, want one summary", f.shown, f.sounds)
	}
}

// TestMain sets a time zone in which a forgotten conversion is visible.
func TestMain(m *testing.M) {
	time.Local = time.FixedZone("test", 2*3600)
	os.Exit(m.Run())
}

func TestReminders(t *testing.T) {
	f := newFakeApp()
	at := func(d time.Duration) string { return testNow.Add(d).Format(time.RFC3339) }
	f.events = []apiEvent{
		{ID: "soon", Subject: "Soon", Start: at(5 * time.Minute), Location: "Room 1"},
		{ID: "later", Subject: "Later", Start: at(25 * time.Minute)},
		{ID: "past", Subject: "Past", Start: at(-10 * time.Minute)},
		{ID: "day", Subject: "All day", Start: "2026-02-01", AllDay: true},
		{ID: "bad", Subject: "Bad start", Start: "not-a-date"},
	}
	w := f.watcher()
	w.check(context.Background())
	next := w.remind()
	if len(f.shown) != 1 || f.shown[0] != "Upcoming: Soon|Starts in 5 min · 12:05 · Room 1" {
		t.Errorf("shown %q, want the time in the local zone", f.shown)
	}
	// The next reminder is due on time, however rarely mail is checked.
	if want := testNow.Add(15 * time.Minute); !next.Equal(want) {
		t.Errorf("next reminder at %v, want %v", next, want)
	}
	f.now = next
	w.remind()
	w.remind()
	if len(f.shown) != 2 || !strings.HasPrefix(f.shown[1], "Upcoming: Later|Starts in 10 min") {
		t.Errorf("shown %q", f.shown)
	}
	// A moved event is announced again.
	f.events = []apiEvent{{ID: "later", Subject: "Later", Start: at(24 * time.Minute)}}
	w.check(context.Background())
	if w.remind(); len(f.shown) != 3 {
		t.Errorf("shown %q", f.shown)
	}
}

func TestNotificationsCanBeSwitchedOnLater(t *testing.T) {
	f := newFakeApp()
	f.settings.Notifications.Desktop = false
	w := f.watcher()
	w.check(context.Background())
	if len(f.requests) != 0 {
		t.Errorf("requests while switched off: %q", f.requests)
	}
	f.settings.Notifications.Desktop = true
	w.check(context.Background())
	f.mail["a@x.com"] = []apiMessage{mail("n", 0)}
	if w.check(context.Background()); len(f.shown) != 1 {
		t.Errorf("shown %q", f.shown)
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
