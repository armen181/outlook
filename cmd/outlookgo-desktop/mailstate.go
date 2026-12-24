package main

import (
	"strings"
	"time"
)

// mailState remembers which unread messages of an account are known.
type mailState struct {
	primed bool
	since  time.Time // mail received before this is never announced
	seen   map[string]time.Time
}

// arrivalSlack covers messages that become visible slightly out of order.
const arrivalSlack = 10 * time.Minute

// fresh returns the messages that arrived since the last call. The first call
// only takes stock, so mail from before the start is not announced; neither is
// older unread mail that moves up when newer messages are read.
func (st *mailState) fresh(msgs []apiMessage, now time.Time) []apiMessage {
	if st.seen == nil {
		st.seen = map[string]time.Time{}
	}
	var out []apiMessage
	var newest time.Time
	for _, m := range msgs {
		date, err := time.Parse(time.RFC3339, m.Date)
		if m.ID == "" || err != nil {
			continue
		}
		if date.After(newest) {
			newest = date
		}
		if _, known := st.seen[m.ID]; known {
			continue
		}
		st.seen[m.ID] = date
		if st.primed && !date.Before(st.since) {
			out = append(out, m)
		}
	}
	if !st.primed {
		st.primed = true
		if st.since = newest; newest.IsZero() {
			st.since = now.Add(-time.Hour) // allows for clocks that differ
		}
	}
	if limit := newest.Add(-arrivalSlack); limit.After(st.since) {
		st.since = limit
	}
	for id, date := range st.seen {
		if date.Before(st.since) {
			delete(st.seen, id)
		}
	}
	return out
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
