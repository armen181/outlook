package main

import (
	"context"
	"fmt"
	"log"
	"math"
	"net/url"
	"sync"
	"time"

	"outlookgo/internal/config"
)

// apiMessage mirrors the server's message summary.
type apiMessage struct {
	ID       string `json:"id"`
	Subject  string `json:"subject"`
	From     string `json:"from"`
	FromName string `json:"fromName"`
	Preview  string `json:"preview"`
	Date     string `json:"date"`
}

// apiEvent mirrors the server's calendar event.
type apiEvent struct {
	ID       string `json:"id"`
	Subject  string `json:"subject"`
	Start    string `json:"start"`
	AllDay   bool   `json:"allDay"`
	Location string `json:"location"`
}

// watcherDeps is what the watcher needs from the application.
type watcherDeps struct {
	settings func() config.Settings
	accounts func() (emails []string, hasCalendar map[string]bool)
	get      func(ctx context.Context, path string, out any) error
	show     func(title, body string, onClick func())
	sound    func(file string)
	// openMessage and openEvent run when a notification is clicked.
	openMessage func(account, id string)
	openEvent   func(account string, ev apiEvent)
	now         func() time.Time
}

// mailWatcher checks all accounts for new unread mail and upcoming events and
// raises desktop notifications.
type mailWatcher struct {
	watcherDeps
	wake chan bool // true = check right away

	mu       sync.Mutex
	mail     map[string]*mailState
	events   map[string][]apiEvent
	reminded map[string]time.Time // event start by event key
	failed   map[string]string    // last error by check, to log each once
}

func newMailWatcher(deps watcherDeps) *mailWatcher {
	return &mailWatcher{
		watcherDeps: deps,
		wake:        make(chan bool, 1),
		mail:        map[string]*mailState{},
		events:      map[string][]apiEvent{},
		reminded:    map[string]time.Time{},
		failed:      map[string]string{},
	}
}

// poke makes the watcher look at the settings again, or check right away.
func (w *mailWatcher) poke(checkNow bool) {
	if checkNow {
		select {
		case <-w.wake: // replace a weaker request
		default:
		}
	}
	select {
	case w.wake <- checkNow:
	default:
	}
}

func (w *mailWatcher) pollInterval() time.Duration {
	return max(10*time.Second, time.Duration(w.settings().Notifications.PollSeconds)*time.Second)
}

// run checks until ctx ends. While notifications are off it only sleeps.
func (w *mailWatcher) run(ctx context.Context) {
	var lastCheck time.Time
	for {
		var timer <-chan time.Time
		if w.settings().Notifications.Desktop {
			if w.now().Sub(lastCheck) >= w.pollInterval() {
				w.check(ctx)
				lastCheck = w.now()
			}
			next := lastCheck.Add(w.pollInterval())
			if reminder := w.remind(); !reminder.IsZero() && reminder.Before(next) {
				next = reminder
			}
			timer = time.After(max(time.Second, next.Sub(w.now())))
		}
		select {
		case <-ctx.Done():
			return
		case <-timer:
		case checkNow := <-w.wake:
			if checkNow {
				lastCheck = time.Time{}
			}
		}
	}
}

// check looks for new mail and refreshes the list of upcoming events.
func (w *mailWatcher) check(ctx context.Context) {
	n := w.settings().Notifications
	if !n.Desktop {
		return
	}
	accounts, hasCalendar := w.accounts()
	fresh := make([][]apiMessage, len(accounts))
	var wg sync.WaitGroup
	for i, acct := range accounts { // one unreachable server must not delay the others
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
			defer cancel()
			if n.Mail {
				fresh[i] = w.newMail(ctx, acct)
			}
			if n.Calendar && hasCalendar[acct] {
				w.loadEvents(ctx, acct, n.CalendarMinutes)
			}
		}()
	}
	wg.Wait()

	total := 0
	for _, msgs := range fresh {
		total += len(msgs)
	}
	switch {
	case total == 0:
		return
	case total > 3:
		w.show(fmt.Sprintf("%d new messages", total), "Open Outlook Go to read them", func() { w.openMessage("", "") })
	default:
		for i, msgs := range fresh {
			for _, m := range msgs {
				title, body := notificationFor(m, n.Preview)
				if len(accounts) > 1 {
					body += "\n" + accounts[i]
				}
				w.show(title, body, func() { w.openMessage(accounts[i], m.ID) })
			}
		}
	}
	w.playSound()
}

func (w *mailWatcher) playSound() {
	if n := w.settings().Notifications; n.Sound {
		w.sound(n.SoundFile)
	}
}

func (w *mailWatcher) newMail(ctx context.Context, account string) []apiMessage {
	var resp struct {
		Messages []apiMessage `json:"messages"`
	}
	err := w.get(ctx, "/api/mail/messages?folder=inbox&unread=1&top=20&refresh=1&account="+url.QueryEscape(account), &resp)
	w.logOnce("mail", account, err)
	if err != nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	st := w.mail[account]
	if st == nil {
		st = &mailState{}
		w.mail[account] = st
	}
	return st.fresh(resp.Messages, w.now())
}

func (w *mailWatcher) loadEvents(ctx context.Context, account string, lead int) {
	var resp struct {
		Events []apiEvent `json:"events"`
	}
	const layout = "2006-01-02T15:04"
	now := w.now()
	// Everything that needs a reminder before the next check.
	until := now.Add(time.Duration(lead)*time.Minute + 2*w.pollInterval() + time.Minute)
	err := w.get(ctx, fmt.Sprintf("/api/calendar?from=%s&to=%s&account=%s",
		now.Local().Format(layout), until.Local().Format(layout), url.QueryEscape(account)), &resp)
	w.logOnce("calendar", account, err)
	if err != nil {
		return // keep reminding of the events known so far
	}
	w.mu.Lock()
	w.events[account] = resp.Events
	w.mu.Unlock()
}

// logOnce reports a failing check when it starts failing, not on every poll.
func (w *mailWatcher) logOnce(kind, account string, err error) {
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	key := kind + "|" + account
	if msg != "" && w.failed[key] != msg {
		log.Printf("notify: %s check failed: %v", kind, err)
	}
	w.failed[key] = msg
}

// remind announces the events that are due and returns when the next one is
// (zero if none is known).
func (w *mailWatcher) remind() (next time.Time) {
	n := w.settings().Notifications
	if !n.Desktop || !n.Calendar {
		return next
	}
	now := w.now()
	shown := false
	w.mu.Lock()
	defer w.mu.Unlock()
	for key, start := range w.reminded {
		if start.Before(now.Add(-24 * time.Hour)) {
			delete(w.reminded, key)
		}
	}
	for account, events := range w.events {
		for _, ev := range events {
			start, err := time.Parse(time.RFC3339, ev.Start)
			key := account + "|" + ev.ID + "|" + ev.Start
			if _, done := w.reminded[key]; err != nil || ev.AllDay || done || start.Before(now) {
				continue
			}
			if due := start.Add(-time.Duration(n.CalendarMinutes) * time.Minute); due.After(now) {
				if next.IsZero() || due.Before(next) {
					next = due
				}
				continue
			}
			w.reminded[key] = start
			w.show("Upcoming: "+ev.Subject, reminderText(ev, start, now), func() { w.openEvent(account, ev) })
			shown = true
		}
	}
	if shown {
		w.playSound()
	}
	return next
}

func reminderText(ev apiEvent, start, now time.Time) string {
	text := "Starts now"
	if mins := int(math.Ceil(start.Sub(now).Minutes())); mins > 0 {
		text = fmt.Sprintf("Starts in %d min", mins)
	}
	text += " · " + start.Local().Format("15:04")
	if ev.Location != "" {
		text += " · " + ev.Location
	}
	return text
}
