package main

import (
	"context"
	"fmt"
	"log"
	"net/url"
	"strings"
	"time"

	"outlookgo/internal/config"
	"outlookgo/internal/notify"
	"outlookgo/internal/server"
)

// apiMessage mirrors the server's message summary.
type apiMessage struct {
	ID       string `json:"id"`
	Subject  string `json:"subject"`
	From     string `json:"from"`
	FromName string `json:"fromName"`
	Preview  string `json:"preview"`
}

// apiEvent mirrors the server's calendar event.
type apiEvent struct {
	ID      string `json:"id"`
	Subject string `json:"subject"`
	Start   string `json:"start"`
	AllDay  bool   `json:"allDay"`
}

// mailWatcher polls the local API for new unread mail and upcoming calendar
// events and raises desktop notifications.
type mailWatcher struct {
	srv     *server.Server
	notify  *notify.Notifier
	noSound bool

	seenMail  map[string]bool
	seenEvent map[string]bool
}

func newMailWatcher(srv *server.Server, n *notify.Notifier, noSound bool) *mailWatcher {
	return &mailWatcher{
		srv:       srv,
		notify:    n,
		noSound:   noSound,
		seenMail:  map[string]bool{},
		seenEvent: map[string]bool{},
	}
}

// settings reloads the settings from disk so UI changes apply without a restart.
func (w *mailWatcher) settings() config.Settings {
	cfg, err := config.Load()
	if err != nil {
		return config.DefaultSettings()
	}
	return cfg.EffectiveSettings()
}

func (w *mailWatcher) run(ctx context.Context) {
	// Prime first so existing mail does not notify on startup.
	settings := w.settings()
	w.tick(ctx, settings, false)

	for {
		settings = w.settings()
		interval := time.Duration(settings.Notifications.PollSeconds) * time.Second
		if interval < 10*time.Second {
			interval = 10 * time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
		w.tick(ctx, settings, true)
	}
}

// tick performs one check cycle; when notifyNow is false new items are only
// marked as seen.
func (w *mailWatcher) tick(ctx context.Context, settings config.Settings, notifyNow bool) {
	if !settings.Notifications.Desktop {
		return
	}
	alerted := false

	if settings.Notifications.Mail {
		msgs, err := w.unreadMail(ctx)
		if err != nil {
			log.Printf("notify: mail check failed: %v", err)
		} else {
			alerts := newMailAlerts(w.seenMail, msgs, notifyNow)
			for i, m := range alerts {
				if i >= 3 {
					break
				}
				title, body := notificationFor(m, settings.Notifications.Preview)
				if _, err := w.notify.Notify(title, body, 8000); err != nil {
					log.Printf("notify: %v", err)
				}
				alerted = true
			}
			if len(alerts) > 3 {
				if _, err := w.notify.Notify(
					fmt.Sprintf("%d new messages", len(alerts)),
					"Open Outlook Go to read them", 8000); err == nil {
					alerted = true
				}
			}
		}
	}

	if settings.Notifications.Calendar {
		events, err := w.upcomingEvents(ctx, settings.Notifications.CalendarMinutes)
		if err != nil {
			log.Printf("notify: calendar check failed: %v", err)
		} else {
			alerts := calendarAlerts(w.seenEvent, events, time.Now(), settings.Notifications.CalendarMinutes)
			for _, ev := range alerts {
				start, err := time.Parse(time.RFC3339, ev.Start)
				if err != nil {
					continue
				}
				mins := int(time.Until(start).Minutes())
				if mins < 1 {
					mins = 1
				}
				title := "Upcoming: " + ev.Subject
				body := fmt.Sprintf("Starts in %d min · %s", mins, start.Format("15:04"))
				if _, err := w.notify.Notify(title, body, 8000); err != nil {
					log.Printf("notify: %v", err)
				}
				alerted = true
			}
		}
	}

	if alerted && settings.Notifications.Sound && !w.noSound {
		notify.PlaySound(settings.Notifications.SoundFile)
	}
}

// --- decision helpers (pure, unit-tested) ---

// newMailAlerts marks messages as seen and returns the ones that are new.
// On the priming pass nothing is returned but everything is marked.
func newMailAlerts(seen map[string]bool, msgs []apiMessage, notifyNow bool) []apiMessage {
	var alerts []apiMessage
	for _, m := range msgs {
		if m.ID == "" || seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		if notifyNow {
			alerts = append(alerts, m)
		}
	}
	return alerts
}

// calendarAlerts returns events starting within the reminder window that have
// not been notified yet.
func calendarAlerts(seen map[string]bool, events []apiEvent, now time.Time, minutes int) []apiEvent {
	var alerts []apiEvent
	horizon := now.Add(time.Duration(minutes) * time.Minute)
	for _, ev := range events {
		if ev.AllDay || ev.Start == "" {
			continue
		}
		start, err := time.Parse(time.RFC3339, ev.Start)
		if err != nil {
			continue
		}
		if start.Before(now) || start.After(horizon) {
			continue
		}
		key := ev.ID + "|" + ev.Start
		if seen[key] {
			continue
		}
		seen[key] = true
		alerts = append(alerts, ev)
	}
	return alerts
}

// notificationFor renders a mail notification's title and body.
func notificationFor(m apiMessage, preview bool) (string, string) {
	title := strings.TrimSpace(m.FromName)
	if title == "" {
		title = strings.TrimSpace(m.From)
	}
	if title == "" {
		title = "New message"
	}
	body := m.Subject
	if body == "" {
		body = "(no subject)"
	}
	if preview && m.Preview != "" {
		body += "\n" + m.Preview
	}
	return title, body
}

// --- API access ---

// get talks to the app handler in-process (no HTTP socket).
func (w *mailWatcher) get(ctx context.Context, path string, out any) error {
	return w.srv.InternalGet(ctx, path, out)
}

// defaultAccount returns the account reference to watch.
func (w *mailWatcher) defaultAccount(ctx context.Context) string {
	var resp struct {
		Default string `json:"default"`
	}
	if err := w.get(ctx, "/api/accounts", &resp); err != nil {
		return ""
	}
	return resp.Default
}

func (w *mailWatcher) unreadMail(ctx context.Context) ([]apiMessage, error) {
	var resp struct {
		Messages []apiMessage `json:"messages"`
	}
	path := "/api/mail/messages?folder=inbox&unread=1&top=20&refresh=1"
	if acct := w.defaultAccount(ctx); acct != "" {
		path += "&account=" + url.QueryEscape(acct)
	}
	if err := w.get(ctx, path, &resp); err != nil {
		return nil, err
	}
	return resp.Messages, nil
}

func (w *mailWatcher) upcomingEvents(ctx context.Context, minutes int) ([]apiEvent, error) {
	var resp struct {
		Events []apiEvent `json:"events"`
	}
	now := time.Now()
	path := fmt.Sprintf("/api/calendar?from=%s&to=%s",
		now.Format("2006-01-02T15:04"),
		now.Add(time.Duration(minutes+2)*time.Minute).Format("2006-01-02T15:04"))
	if acct := w.defaultAccount(ctx); acct != "" {
		path += "&account=" + url.QueryEscape(acct)
	}
	if err := w.get(ctx, path, &resp); err != nil {
		return nil, err
	}
	return resp.Events, nil
}
