package server

import (
	"outlookgo/internal/testutil"
	"strings"
	"testing"
	"time"
)

func TestShortWindowKeepsWiderCalendarCache(t *testing.T) {
	testConfigDir(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)
	h := testHandler(s)
	f := newGraphFixture(t)
	cal := "/api/calendar?account=" + acct.Email

	doJSON(t, h, "GET", cal+"&from=2026-02-01&to=2026-03-10", nil)
	ageCache(t, s.calendarCachePath(acct.Key()))
	// The reminder watcher asks for the next few minutes only.
	doJSON(t, h, "GET", cal+"&from=2026-02-20T08:00&to=2026-02-20T08:12", nil)
	testutil.WaitFor(t, 3*time.Second, "the background refresh", func() bool {
		return countRequests(t, f, "/calendarView") >= 2 && !s.calendarRefreshing(acct.Key())
	})
	_, body := doJSON(t, h, "GET", cal+"&from=2026-02-01&to=2026-02-28", nil)
	if n := len(body["events"].([]any)); n != 1 {
		t.Errorf("events after a short refresh = %d, want 1", n)
	}
	if body["refreshing"] == true {
		t.Error("the refreshed month is still reported as out of date")
	}
}

func TestCalendarEditsShowImmediately(t *testing.T) {
	testConfigDir(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)
	h := testHandler(s)
	newGraphFixture(t)
	cal := "/api/calendar?account=" + acct.Email + "&from=2026-02-01&to=2026-02-28"
	events := "/api/calendar/events?account=" + acct.Email

	doJSON(t, h, "GET", cal, nil)
	if code, body := doJSON(t, h, "DELETE", events+"&id=ev1", nil); code != 200 {
		t.Fatalf("delete: %d %v", code, body)
	}
	cache, err := s.loadCalendarCache(acct.Key())
	if err != nil {
		t.Fatal(err)
	}
	if len(cache.Events) != 0 {
		t.Errorf("a deleted event is still cached: %+v", cache.Events)
	}

	if code, body := doJSON(t, h, "POST", events, map[string]any{"subject": "Standup", "start": "2026-02-01 09:00"}); code != 200 {
		t.Fatalf("create: %d %v", code, body)
	}
	_, body := doJSON(t, h, "GET", cal, nil)
	if list, _ := body["events"].([]any); len(list) != 1 {
		t.Errorf("the created event is missing: %v", body["events"])
	}
	if body["refreshing"] != true {
		t.Error("an edited calendar should be confirmed with the server")
	}
}

func TestRespondUpdatesCachedEvent(t *testing.T) {
	testConfigDir(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)
	h := testHandler(s)
	newGraphFixture(t)
	doJSON(t, h, "GET", "/api/calendar?account="+acct.Email+"&from=2026-02-01&to=2026-02-28", nil)
	for response, want := range map[string]string{"accept": "accepted", "tentativelyAccept": "tentativelyAccepted", "decline": "declined"} {
		doJSON(t, h, "POST", "/api/calendar/respond", map[string]any{"account": acct.Email, "id": "ev1", "response": response})
		cache, err := s.loadCalendarCache(acct.Key())
		if err != nil {
			t.Fatal(err)
		}
		if len(cache.Events) != 1 || cache.Events[0].MyResponse != want {
			t.Errorf("%s: cached = %+v, want response %q", response, cache.Events, want)
		}
	}
}

func TestFilterEventsKeepsOverlapping(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 5, d, 0, 0, 0, 0, time.Local) }
	stamp := func(d, h int) string {
		return time.Date(2026, 5, d, h, 0, 0, 0, time.Local).UTC().Format(time.RFC3339)
	}
	for _, tc := range []struct {
		name       string
		start, end string
		allDay     bool
		want       bool
	}{
		{"inside", stamp(11, 9), stamp(11, 10), false, true},
		{"started before and still running", stamp(8, 9), stamp(12, 9), false, true},
		{"ended before", stamp(8, 9), stamp(9, 9), false, false},
		{"starts at the end of the window", stamp(13, 0), stamp(13, 1), false, false},
		{"multi-day all-day", "2026-05-08", "2026-05-12", true, true},
		{"all-day ending at the window start", "2026-05-08", "2026-05-10", true, false},
		{"no duration", stamp(11, 9), stamp(11, 9), false, true},
	} {
		got := filterEventsByRange([]calendarEventDTO{{ID: "x", Start: tc.start, End: tc.end, AllDay: tc.allDay}}, day(10), day(13))
		if (len(got) == 1) != tc.want {
			t.Errorf("%s: kept = %v, want %v", tc.name, len(got) == 1, tc.want)
		}
	}
}

func TestAllDayEventsKeepTheirDate(t *testing.T) {
	orig := time.Local
	defer func() { time.Local = orig }()
	for _, zone := range []int{-8, 0, 4} {
		time.Local = time.FixedZone("test", zone*3600)
		in, err := buildEventInput(eventRequest{Subject: "Trip", Start: "2026-05-10T14:00", End: "2026-05-11T15:00", AllDay: true})
		if err != nil {
			t.Fatal(err)
		}
		// Graph requires midnight, and the end day is exclusive.
		if !strings.HasPrefix(in.Start.DateTime, "2026-05-10T00:00:00") || !strings.HasPrefix(in.End.DateTime, "2026-05-12T00:00:00") {
			t.Errorf("zone %d: request = %s .. %s", zone, in.Start.DateTime, in.End.DateTime)
		}
		ev := graphEventFixture()
		ev.IsAllDay, ev.Start, ev.End = true, in.Start, in.End
		if dto := eventDTO(ev, ""); dto.Start != "2026-05-10" || dto.End != "2026-05-12" {
			t.Errorf("zone %d: shown as %s .. %s", zone, dto.Start, dto.End)
		}
		allDay, start, end := true, "2026-05-10", "2026-05-10"
		fields, err := patchFields(eventPatch{AllDay: &allDay, Start: &start, End: &end})
		if err != nil {
			t.Fatal(err)
		}
		if got := fields["end"]; !strings.Contains(strings.ToLower(jsonText(t, got)), "2026-05-11t00:00:00") {
			t.Errorf("zone %d: patched end = %v", zone, got)
		}
	}
}
