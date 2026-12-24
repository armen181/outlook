package server

import (
	"net/http"
	"net/url"
	"outlookgo/internal/config"
	"outlookgo/internal/graph"
	"strings"
	"testing"
	"time"
)

func TestCalendarEventValidation(t *testing.T) {
	testConfigDir(t)
	newGraphFixture(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)
	h := testHandler(s)

	if code, _ := doJSON(t, h, "PUT", "/api/calendar/events", map[string]any{}); code != http.StatusMethodNotAllowed {
		t.Errorf("PUT code = %d", code)
	}
	if code, _ := doJSON(t, h, "PATCH", "/api/calendar/events?account="+acct.Email, map[string]any{"subject": "x"}); code != http.StatusBadRequest {
		t.Errorf("patch without id code = %d", code)
	}
	if code, _ := doJSON(t, h, "DELETE", "/api/calendar/events?account="+acct.Email, nil); code != http.StatusBadRequest {
		t.Errorf("delete without id code = %d", code)
	}
	if code, _ := doJSON(t, h, "POST", "/api/calendar/respond", map[string]any{"account": acct.Email}); code != http.StatusBadRequest {
		t.Errorf("respond without id code = %d", code)
	}
	if code, _ := doJSON(t, h, "PUT", "/api/calendar/events?account="+acct.Email, nil); code != http.StatusMethodNotAllowed {
		t.Errorf("PUT events code = %d", code)
	}
	if code, _ := doJSON(t, h, "POST", "/api/calendar/events", map[string]any{
		"account": acct.Email, "start": "2026-02-01T12:00", "end": "2026-02-01T11:00",
	}); code != http.StatusBadRequest {
		t.Errorf("end-before-start code = %d", code)
	}
}

func TestCalendarRangeExplicitWindow(t *testing.T) {
	testConfigDir(t)
	fx := newGraphFixture(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)

	code, body := doJSON(t, testHandler(s), "GET",
		"/api/calendar?account="+acct.Email+"&from=2026-02-01&to=2026-02-28", nil)
	if code != 200 {
		t.Fatalf("code=%d body=%v", code, body)
	}
	from, err := time.ParseInLocation("2006-01-02", "2026-02-01", time.Local)
	if err != nil {
		t.Fatal(err)
	}
	want := "startDateTime=" + url.QueryEscape(from.UTC().Format(time.RFC3339))
	if !strings.Contains(fx.last().Query, want) {
		t.Errorf("query = %s, want %s", fx.last().Query, want)
	}
}

func graphEventFixture() graph.Event {
	return graph.Event{
		ID:        "ev1",
		Subject:   "Standup",
		Start:     graph.NewDateTimeTimeZone(time.Date(2026, 2, 1, 9, 0, 0, 0, time.UTC)),
		End:       graph.NewDateTimeTimeZone(time.Date(2026, 2, 1, 9, 30, 0, 0, time.UTC)),
		Location:  &graph.Location{DisplayName: "Room 1"},
		Organizer: &graph.Recipient{EmailAddress: graph.EmailAddress{Name: "Alice", Address: "alice@example.com"}},
		Attendees: []graph.Attendee{{
			EmailAddress: graph.EmailAddress{Address: "bob@example.com"},
			Status:       &graph.ResponseStatus{Response: "accepted"},
		}},
		ResponseStatus: &graph.ResponseStatus{Response: "organizer"},
		OnlineMeeting:  &graph.OnlineMeetingInfo{JoinURL: "https://teams.example/join"},
	}
}

func graphEventFixtureInvite() graph.Event {
	ev := graphEventFixture()
	ev.Organizer = &graph.Recipient{EmailAddress: graph.EmailAddress{Name: "Maya", Address: "maya@example.com"}}
	ev.ResponseStatus = &graph.ResponseStatus{Response: "notResponded"}
	return ev
}

func TestEventDTOMapping(t *testing.T) {
	ev := graphEventFixture()
	dto := eventDTO(ev, "alice@example.com")
	if dto.Subject != "Standup" || dto.Location != "Room 1" {
		t.Fatalf("dto = %+v", dto)
	}
	if !dto.IsOrganizer || dto.MyResponse != "organizer" {
		t.Errorf("organizer flags = %+v", dto)
	}
	if len(dto.Attendees) != 1 || dto.Attendees[0].Status != "accepted" {
		t.Errorf("attendees = %+v", dto.Attendees)
	}
	if dto.Start == "" || dto.End == "" {
		t.Errorf("times = %+v", dto)
	}

	invite := eventDTO(graphEventFixtureInvite(), "alice@example.com")
	if invite.IsOrganizer {
		t.Error("invite should not mark self as organizer")
	}
	if invite.MyResponse != "notResponded" {
		t.Errorf("response = %q", invite.MyResponse)
	}
}

func TestCalendarCacheRoundTrip(t *testing.T) {
	testConfigDir(t)
	s := newTestServer(t)
	acct := config.Account{Email: "cache@example.com"}
	cache := &calendarCache{Updated: time.Now(), Events: []calendarEventDTO{{ID: "e1"}}}
	if err := s.saveCalendarCache(acct.Key(), cache); err != nil {
		t.Fatal(err)
	}
	got, err := s.loadCalendarCache(acct.Key())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Events) != 1 || got.Events[0].ID != "e1" {
		t.Fatalf("cache = %+v", got)
	}
	if _, err := s.loadCalendarCache("missing@example.com"); err == nil {
		t.Error("expected error for missing cache")
	}
}

// An empty list removes the attendees; null is refused by the service.
func TestPatchRemovesAllAttendees(t *testing.T) {
	testConfigDir(t)
	fx := newGraphFixture(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)

	code, body := doJSON(t, testHandler(s), "PATCH", "/api/calendar/events?account="+acct.Email+"&id=ev1",
		map[string]any{"attendees": []string{}})
	if code != 200 {
		t.Fatalf("code=%d body=%v", code, body)
	}
	if got := string(fx.last().Body); got != `{"attendees":[]}` {
		t.Errorf("sent %s, want an empty list", got)
	}
}

// Refreshing has to update what is on the screen, not only the next weeks.
func TestCalendarSyncUsesTheVisibleRange(t *testing.T) {
	testConfigDir(t)
	fx := newGraphFixture(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)

	code, body := doJSON(t, testHandler(s), "POST", "/api/calendar/sync?account="+acct.Email+"&from=2031-05-04&to=2031-05-11", nil)
	if code != 200 {
		t.Fatalf("code=%d body=%v", code, body)
	}
	if query := fx.last().Query; !strings.Contains(query, "startDateTime=2031-0") {
		t.Errorf("query = %s, want the month of May 2031", query)
	}
	if code, _ := doJSON(t, testHandler(s), "POST", "/api/calendar/sync?account="+acct.Email+"&from=2031-05-04&to=2031-05-01", nil); code != http.StatusBadRequest {
		t.Errorf("reversed range: code = %d", code)
	}
}
