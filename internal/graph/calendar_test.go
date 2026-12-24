package graph

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDateTimeTimeZone(t *testing.T) {
	when := time.Date(2026, 2, 1, 14, 30, 0, 0, time.UTC)
	d := NewDateTimeTimeZone(when)
	if d.TimeZone != "UTC" || d.DateTime != "2026-02-01T14:30:00.0000000" {
		t.Fatalf("d = %+v", d)
	}
	back := d.Time()
	if !back.Equal(when) {
		t.Errorf("round trip = %v", back)
	}

	// Graph can also return fractional seconds or plain RFC3339.
	for _, s := range []string{"2026-02-01T14:30:00.1234567", "2026-02-01T14:30:00", "2026-02-01T14:30:00Z"} {
		if got := (DateTimeTimeZone{DateTime: s, TimeZone: "UTC"}).Time(); got.IsZero() {
			t.Errorf("failed to parse %q", s)
		}
	}
	if got := (DateTimeTimeZone{}).Time(); !got.IsZero() {
		t.Errorf("empty should be zero, got %v", got)
	}
}

func TestEventTimeString(t *testing.T) {
	start := NewDateTimeTimeZone(time.Date(2026, 2, 1, 9, 0, 0, 0, time.UTC))
	end := NewDateTimeTimeZone(time.Date(2026, 2, 1, 10, 30, 0, 0, time.UTC))
	ev := &Event{Start: start, End: end}
	if got := eventTimeString(ev, time.UTC); !strings.Contains(got, "09:00-10:30") {
		t.Errorf("same-day = %q", got)
	}
	multi := &Event{Start: start, End: NewDateTimeTimeZone(time.Date(2026, 2, 3, 10, 0, 0, 0, time.UTC))}
	if got := eventTimeString(multi, time.UTC); !strings.Contains(got, " - ") {
		t.Errorf("multi-day = %q", got)
	}
	allDay := &Event{Start: start, End: end, IsAllDay: true}
	if got := eventTimeString(allDay, time.UTC); !strings.Contains(got, "all day") {
		t.Errorf("all-day = %q", got)
	}
	if got := eventTimeString(&Event{}, time.UTC); got != "" {
		t.Errorf("zero = %q", got)
	}
}

func TestParseWhen(t *testing.T) {
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.Local)
	cases := map[string]time.Time{
		"2026-02-01 14:30":     time.Date(2026, 2, 1, 14, 30, 0, 0, time.Local),
		"2026-02-01T14:30":     time.Date(2026, 2, 1, 14, 30, 0, 0, time.Local),
		"2026-02-01":           time.Date(2026, 2, 1, 0, 0, 0, 0, time.Local),
		"2026-02-01 14:30:45":  time.Date(2026, 2, 1, 14, 30, 45, 0, time.Local),
		"09:15":                time.Date(2026, 3, 10, 9, 15, 0, 0, time.Local),
		"2026-02-01T14:30:00Z": time.Date(2026, 2, 1, 14, 30, 0, 0, time.UTC),
	}
	for in, want := range cases {
		got, err := ParseWhen(in, now)
		if err != nil {
			t.Errorf("ParseWhen(%q): %v", in, err)
			continue
		}
		if !got.Equal(want) {
			t.Errorf("ParseWhen(%q) = %v, want %v", in, got, want)
		}
	}
	if _, err := ParseWhen("not a date", now); err == nil {
		t.Error("expected error for garbage input")
	}
	if _, err := ParseWhen("", now); err == nil {
		t.Error("expected error for empty input")
	}
}

func TestListCalendars(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/me/calendars" {
			t.Errorf("path = %s", r.URL.Path)
		}
		io.WriteString(w, `{"value":[{"id":"cal1","name":"Calendar","isDefaultCalendar":true,"canEdit":true,"hexColor":"#0F6CBD"}]}`)
	})
	cals, err := c.ListCalendars(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(cals) != 1 || cals[0].ID != "cal1" || !cals[0].IsDefaultCalendar {
		t.Fatalf("calendars = %+v", cals)
	}
}

func TestCalendarViewRequest(t *testing.T) {
	var gotPath, gotQuery, gotPrefer string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		gotPrefer = r.Header.Get("Prefer")
		io.WriteString(w, `{"value":[{
			"id":"ev1","subject":"Standup",
			"start":{"dateTime":"2026-02-01T09:00:00.0000000","timeZone":"UTC"},
			"end":{"dateTime":"2026-02-01T09:30:00.0000000","timeZone":"UTC"},
			"location":{"displayName":"Room 1"},
			"organizer":{"emailAddress":{"name":"Alice","address":"alice@example.com"}},
			"attendees":[{"emailAddress":{"address":"bob@example.com"},"type":"required","status":{"response":"accepted"}}],
			"responseStatus":{"response":"organizer"},
			"onlineMeeting":{"joinUrl":"https://teams.example/join"},
			"isAllDay":false}]}`)
	})

	from := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	events, err := c.CalendarView(context.Background(), from, to, 100)
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/me/calendarView" {
		t.Errorf("path = %s", gotPath)
	}
	for _, want := range []string{"startDateTime=2026-02-01T00%3A00%3A00Z", "endDateTime=2026-03-01T00%3A00%3A00Z", "%24top=100", "%24orderby=start%2FdateTime"} {
		if !strings.Contains(gotQuery, want) {
			t.Errorf("query %q missing %q", gotQuery, want)
		}
	}
	if gotPrefer != `outlook.timezone="UTC"` {
		t.Errorf("Prefer = %q", gotPrefer)
	}
	if len(events) != 1 {
		t.Fatalf("events = %d", len(events))
	}
	ev := events[0]
	if ev.Subject != "Standup" || ev.Location.DisplayName != "Room 1" {
		t.Errorf("event = %+v", ev)
	}
	if ev.Start.Time().Hour() != 9 || ev.OnlineMeeting.JoinURL == "" {
		t.Errorf("event times/meeting = %+v", ev)
	}
	if len(ev.Attendees) != 1 || ev.Attendees[0].Status.Response != "accepted" {
		t.Errorf("attendees = %+v", ev.Attendees)
	}
}

func TestCalendarViewPagination(t *testing.T) {
	var srv *httptest.Server
	page := 0
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page++
		if page == 1 {
			io.WriteString(w, `{"value":[{"id":"e1"}],"@odata.nextLink":"`+srv.URL+`/me/calendarView?page=2"}`)
			return
		}
		io.WriteString(w, `{"value":[{"id":"e2"}]}`)
	}))
	defer srv.Close()
	c := NewClientWithHTTP(srv.Client())
	c.Base = srv.URL

	events, err := c.CalendarView(context.Background(), time.Now(), time.Now().Add(time.Hour), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("events = %+v", events)
	}
}

func TestCreateAndUpdateEvent(t *testing.T) {
	var lastPath, lastMethod string
	var lastBody map[string]any
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastMethod = r.URL.Path, r.Method
		data, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(data, &lastBody)
		io.WriteString(w, `{"id":"ev9","subject":"Lunch","start":{"dateTime":"2026-02-01T12:00:00.0000000","timeZone":"UTC"},"end":{"dateTime":"2026-02-01T13:00:00.0000000","timeZone":"UTC"}}`)
	})

	in := EventInput{
		Subject:   "Lunch",
		Start:     NewDateTimeTimeZone(time.Date(2026, 2, 1, 12, 0, 0, 0, time.UTC)),
		End:       NewDateTimeTimeZone(time.Date(2026, 2, 1, 13, 0, 0, 0, time.UTC)),
		Attendees: []Attendee{{EmailAddress: EmailAddress{Address: "bob@example.com"}, Type: "required"}},
	}
	ev, err := c.CreateEvent(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if lastMethod != http.MethodPost || lastPath != "/me/events" || ev.ID != "ev9" {
		t.Fatalf("create = %s %s ev=%+v", lastMethod, lastPath, ev)
	}
	if lastBody["subject"] != "Lunch" {
		t.Errorf("body = %v", lastBody)
	}

	_, err = c.UpdateEvent(context.Background(), "ev9", map[string]any{"subject": "Brunch"})
	if err != nil {
		t.Fatal(err)
	}
	if lastMethod != http.MethodPatch || lastPath != "/me/events/ev9" || lastBody["subject"] != "Brunch" {
		t.Fatalf("update = %s %s %v", lastMethod, lastPath, lastBody)
	}
}

func TestDeleteAndRespondEvent(t *testing.T) {
	var calls []string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		w.WriteHeader(http.StatusAccepted)
	})

	if err := c.DeleteEvent(context.Background(), "ev1"); err != nil {
		t.Fatal(err)
	}
	if err := c.RespondEvent(context.Background(), "ev1", ResponseAccept, "ok", true); err != nil {
		t.Fatal(err)
	}
	if err := c.RespondEvent(context.Background(), "ev1", ResponseDecline, "", true); err != nil {
		t.Fatal(err)
	}
	if err := c.RespondEvent(context.Background(), "ev1", ResponseTentative, "", true); err != nil {
		t.Fatal(err)
	}
	if err := c.RespondEvent(context.Background(), "ev1", "bogus", "", true); err == nil {
		t.Fatal("expected error for invalid response")
	}
	want := []string{
		"DELETE /me/events/ev1",
		"POST /me/events/ev1/accept",
		"POST /me/events/ev1/decline",
		"POST /me/events/ev1/tentativelyAccept",
	}
	for i, w := range want {
		if i >= len(calls) || calls[i] != w {
			t.Fatalf("calls = %v", calls)
		}
	}
}

func TestGetEvent(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/me/events/ev5" || r.Header.Get("Prefer") == "" {
			t.Errorf("request = %s prefer=%q", r.URL.Path, r.Header.Get("Prefer"))
		}
		io.WriteString(w, `{"id":"ev5","subject":"Review"}`)
	})
	ev, err := c.GetEvent(context.Background(), "ev5")
	if err != nil || ev.Subject != "Review" {
		t.Fatalf("event = %+v err=%v", ev, err)
	}
}
