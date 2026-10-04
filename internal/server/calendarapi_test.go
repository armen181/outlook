package server

import (
	"encoding/json"
	"net/http"
	"os"
	"outlookgo/internal/config"
	"outlookgo/internal/graph"
	"strings"
	"testing"
	"time"
)

func TestCalendarRangeSyncAndCacheFallback(t *testing.T) {
	dir := testConfigDir(t)
	fx := newGraphFixture(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)

	// Explicit window around the fixture event (2026-02-01).
	calURL := "/api/calendar?account=" + acct.Email + "&from=2026-02-01&to=2026-02-28"
	code, body := doJSON(t, testHandler(s), "GET", calURL, nil)
	if code != 200 {
		t.Fatalf("calendar code=%d body=%v", code, body)
	}
	events := body["events"].([]any)
	if len(events) != 1 {
		t.Fatalf("events = %v", events)
	}
	ev := events[0].(map[string]any)
	if ev["subject"] != "Standup" || ev["location"] != "Room 1" || ev["isOrganizer"] != true {
		t.Errorf("event = %v", ev)
	}
	if body["stale"] != false || body["syncedAt"] == nil {
		t.Errorf("meta = %v", body)
	}
	if last := fx.last(); last.Path != "/v1.0/me/calendarView" || !strings.Contains(last.Query, "startDateTime=") {
		t.Errorf("graph request = %s?%s", last.Path, last.Query)
	}

	// Cache file written for offline fallback.
	cachePath := dir + "/cache/calendar-" + acct.Key() + ".json"
	if _, err := os.Stat(cachePath); err != nil {
		t.Fatalf("cache file missing: %v", err)
	}

	// A fresh cache is served without touching the network.
	before := len(fx.requests)
	code, body = doJSON(t, testHandler(s), "GET", calURL, nil)
	if code != 200 || body["cached"] != true || body["stale"] != false {
		t.Fatalf("cache-first response code=%d body=%v", code, body)
	}
	if len(fx.requests) != before {
		t.Errorf("a fresh cache must not hit the network")
	}

	// Simulate an outage after the cache went stale: the last copy is served
	// immediately (marked stale) while a background refresh is attempted.
	fx.setCalFail(true)
	ageCache(t, cachePath)
	code, body = doJSON(t, testHandler(s), "GET", calURL, nil)
	if code != 200 || body["stale"] != true || body["cached"] != true {
		t.Fatalf("stale fallback code=%d body=%v", code, body)
	}
	if len(body["events"].([]any)) != 1 {
		t.Errorf("fallback events = %v", body["events"])
	}
}

func TestCalendarCreateUpdateDeleteRespond(t *testing.T) {
	testConfigDir(t)
	fx := newGraphFixture(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)

	code, body := doJSON(t, testHandler(s), "POST", "/api/calendar/events", map[string]any{
		"account": acct.Email, "subject": "Lunch", "start": "2026-02-01T12:00",
		"end": "2026-02-01T13:00", "location": "Cafe", "attendees": []string{"bob@example.com"},
	})
	if code != 200 {
		t.Fatalf("create code=%d body=%v", code, body)
	}
	last := fx.last()
	if last.Path != "/v1.0/me/events" || last.Method != http.MethodPost {
		t.Fatalf("create request = %s %s", last.Method, last.Path)
	}
	var payload map[string]any
	_ = json.Unmarshal(last.Body, &payload)
	if payload["subject"] != "Lunch" {
		t.Errorf("payload = %v", payload)
	}
	start, ok := payload["start"].(map[string]any)
	if !ok || start["timeZone"] != "UTC" {
		t.Fatalf("start payload = %v", payload["start"])
	}
	wantStart, err := graph.ParseWhen("2026-02-01T12:00", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if start["dateTime"] != wantStart.UTC().Format("2006-01-02T15:04:05.0000000") {
		t.Errorf("start = %v, want %v", start["dateTime"], wantStart.UTC())
	}
	if _, ok := payload["end"].(map[string]any); !ok {
		t.Errorf("end missing from payload: %v", payload)
	}

	code, _ = doJSON(t, testHandler(s), "PATCH", "/api/calendar/events?account="+acct.Email+"&id=ev1", map[string]any{
		"subject": "Brunch",
	})
	if code != 200 || fx.last().Method != http.MethodPatch {
		t.Errorf("patch = %d %s", code, fx.last().Method)
	}
	if !strings.Contains(string(fx.last().Body), `"subject":"Brunch"`) {
		t.Errorf("patch body = %s", fx.last().Body)
	}

	code, _ = doJSON(t, testHandler(s), "POST", "/api/calendar/respond", map[string]any{
		"account": acct.Email, "id": "ev1", "response": "accept",
	})
	if code != 200 || !strings.HasSuffix(fx.last().Path, "/accept") {
		t.Errorf("respond = %d %s", code, fx.last().Path)
	}

	code, _ = doJSON(t, testHandler(s), "DELETE", "/api/calendar/events?account="+acct.Email+"&id=ev1", nil)
	if code != 200 || fx.last().Method != http.MethodDelete {
		t.Errorf("delete = %d %s", code, fx.last().Method)
	}

	// Invalid payloads.
	if code, _ := doJSON(t, testHandler(s), "POST", "/api/calendar/events", map[string]any{"account": acct.Email}); code != http.StatusBadRequest {
		t.Errorf("missing start code = %d", code)
	}
	if code, _ := doJSON(t, testHandler(s), "PATCH", "/api/calendar/events?account="+acct.Email+"&id=ev1", map[string]any{}); code != http.StatusBadRequest {
		t.Errorf("empty patch code = %d", code)
	}
}

func TestCalendarManualSync(t *testing.T) {
	testConfigDir(t)
	newGraphFixture(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)

	code, body := doJSON(t, testHandler(s), "POST", "/api/calendar/sync?account="+acct.Email, nil)
	if code != 200 || body["ok"] != true || body["syncedAt"] == nil {
		t.Fatalf("sync code=%d body=%v", code, body)
	}
}

func TestCalendarRequiresGraphAccount(t *testing.T) {
	testConfigDir(t)
	imap := config.Account{Name: "gmail", Email: "bob@gmail.com", Protocol: config.ProtocolIMAP, AuthMethod: config.AuthPassword}
	s := newTestServer(t, imap)

	for _, path := range []string{"/api/calendar?account=" + imap.Email, "/api/calendar/sync?account=" + imap.Email} {
		method := "GET"
		if strings.Contains(path, "sync") {
			method = "POST"
		}
		code, _ := doJSON(t, testHandler(s), method, path, nil)
		if code != http.StatusBadRequest {
			t.Errorf("%s %s code = %d", method, path, code)
		}
	}
}
