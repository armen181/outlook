package server

import (
	"context"
	"strings"
	"testing"
	"time"

	"outlookgo/internal/config"
)

func agentTools(t *testing.T, s *Server) *mcpTools {
	t.Helper()
	return &mcpTools{s: s}
}

// Embedded pictures would fill the context of an agent with base64.
func TestAgentsGetMessagesWithoutPictureData(t *testing.T) {
	acct, _, seen := mailbox(t, map[string]string{
		"/me/messages/m1":                `{"id":"m1","hasAttachments":true,"body":{"contentType":"html","content":"<p>Hi</p><img src=\"cid:logo\">"}}`,
		"/me/messages/m1/attachments":    `{"value":[{"id":"a1","name":"logo.png","contentType":"image/png","size":4,"isInline":true}]}`,
		"/me/messages/m1/attachments/a1": `{"id":"a1","contentType":"image/png","contentId":"logo","contentBytes":"AAAA"}`,
	})
	s := newTestServer(t, *acct)
	msg, err := agentTools(t, s).GetMessage(context.Background(), acct.Email, "inbox", "m1")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(msg.BodyHTML, "base64") || !strings.Contains(msg.BodyHTML, "cid:logo") || len(msg.Attachments) != 1 {
		t.Errorf("html = %q with %d attachments, want the reference only", msg.BodyHTML, len(msg.Attachments))
	}
	if strings.Contains(strings.Join(*seen, " "), "attachments/a1") {
		t.Errorf("the picture was downloaded for nothing: %q", *seen)
	}
	// The page still gets the picture afterwards.
	_, body := doJSON(t, testHandler(s), "GET", "/api/mail/message?id=m1&account="+acct.Email, nil)
	if html, _ := body["html"].(string); !strings.Contains(html, "base64,AAAA") {
		t.Errorf("html for the page = %q", html)
	}
}

func TestAgentsGetTheStateOfIMAPMessages(t *testing.T) {
	testConfigDir(t)
	acct, _ := imapAccount(t)
	s := newTestServer(t, acct)
	tools := agentTools(t, s)
	page, err := tools.ListMessages(context.Background(), acct.Email, "INBOX", "", false, 5, "")
	if err != nil || len(page.Messages) != 1 {
		t.Fatalf("list = %+v, %v", page, err)
	}
	id := page.Messages[0].ID
	for _, read := range []bool{true, false} {
		action := map[bool]string{true: "read", false: "unread"}[read]
		req := map[string]any{"account": acct.Email, "folder": "INBOX", "ids": []string{id}, "action": action}
		if code, body := doJSON(t, testHandler(s), "POST", "/api/mail/action", req); code != 200 {
			t.Fatalf("%s: %d %v", action, code, body)
		}
		msg, err := tools.GetMessage(context.Background(), acct.Email, "INBOX", id)
		if err != nil {
			t.Fatal(err)
		}
		if msg.Read != read {
			t.Errorf("read = %v, want %v", msg.Read, read)
		}
	}
}

func day(year int, month time.Month, d int) calendarEventDTO {
	at := time.Date(year, month, d, 9, 0, 0, 0, time.Local)
	return calendarEventDTO{ID: at.Format("01-02"), Start: at.Format(time.RFC3339), End: at.Add(time.Hour).Format(time.RFC3339)}
}

func eventIDs(events []calendarEventDTO) string {
	var ids []string
	for _, e := range events {
		ids = append(ids, e.ID)
	}
	return strings.Join(ids, " ")
}

// Agents and the agenda take the first events of a range.
func TestEventsStayInOrderWhenAMonthIsRefreshed(t *testing.T) {
	month := func(m time.Month) time.Time { return time.Date(2026, m, 1, 0, 0, 0, 0, time.Local) }
	var c calendarCache
	feb := []calendarEventDTO{day(2026, 2, 20), day(2026, 2, 25)}
	c.merge(month(2), month(4), append(feb, day(2026, 3, 2), day(2026, 3, 4)), time.Now())
	c.merge(month(2), month(3), feb, time.Now())
	allDay := calendarEventDTO{ID: "02-21", Start: "2026-02-21", End: "2026-02-22", AllDay: true}
	c.Events = append(c.Events, allDay) // created by the user just now
	if got, want := eventIDs(filterEventsByRange(c.Events, month(2), month(4))), "02-20 02-21 02-25 03-02 03-04"; got != want {
		t.Errorf("events = %s, want %s", got, want)
	}
}

// The service counts all-day events by UTC, the cache by local days.
func TestRefreshingAMonthDoesNotDuplicateAllDayEvents(t *testing.T) {
	month := func(m time.Month) time.Time { return time.Date(2026, m, 1, 0, 0, 0, 0, time.Local) }
	edge := calendarEventDTO{ID: "edge", Start: "2026-02-28", End: "2026-03-01", AllDay: true}
	var c calendarCache
	c.merge(month(2), month(3), []calendarEventDTO{edge}, time.Now())
	for range 3 {
		c.merge(month(3), month(4), []calendarEventDTO{edge, day(2026, 3, 5)}, time.Now())
	}
	if got := eventIDs(c.Events); got != "edge 03-05" {
		t.Errorf("events = %s, want each once", got)
	}
}

// Without a cache, a reminder check must not load whole months every time.
func TestShortRangesStayShortWithoutACache(t *testing.T) {
	for _, tt := range []struct {
		minutes int
		length  time.Duration
		whole   bool
	}{{0, 12 * time.Minute, false}, {5, 12 * time.Minute, true}, {0, 9 * 24 * time.Hour, true}} {
		testConfigDir(t)
		fx := newGraphFixture(t)
		acct := graphAccount()
		seedToken(t, acct)
		s := newTestServer(t, acct)
		settings := config.DefaultSettings()
		settings.Mail.CacheMinutes = tt.minutes
		s.cfg.Settings = &settings
		from := time.Date(2026, 2, 10, 9, 0, 0, 0, time.Local)
		if _, _, err := s.fetchCalendarRange(context.Background(), &acct, from, from.Add(tt.length)); err != nil {
			t.Fatal(err)
		}
		first := time.Date(2026, 2, 1, 0, 0, 0, 0, time.Local).UTC().Format("2006-01-02T15")
		whole := strings.Contains(fx.last().Query, "startDateTime="+first)
		if whole != tt.whole {
			t.Errorf("cache %d min, range %v: whole months = %v, want %v", tt.minutes, tt.length, whole, tt.whole)
		}
	}
}
