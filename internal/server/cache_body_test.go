package server

import (
	"outlookgo/internal/testutil"
	"testing"
	"time"
)

func TestMailBodyCacheAndInvalidation(t *testing.T) {
	testConfigDir(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)
	h := testHandler(s)
	f := newGraphFixture(t)
	f.mu.Lock()
	f.requests = nil
	f.mu.Unlock()

	url := "/api/mail/message?account=" + acct.Email + "&folder=inbox&id=msg1"
	_, body := doJSON(t, h, "GET", url, nil)
	if body["cached"] == true {
		t.Fatalf("first open should not be cached: %v", body)
	}
	_, body = doJSON(t, h, "GET", url, nil)
	if body["cached"] != true {
		t.Fatalf("second open should be cached: %v", body)
	}
	if n := countRequests(t, f, "/me/messages/msg1"); n != 1 {
		t.Fatalf("message fetches = %d, want 1", n)
	}

	// Moving the message drops its cached body and the list caches.
	if code, _ := doJSON(t, h, "POST", "/api/mail/action", map[string]any{
		"account": acct.Email, "folder": "inbox", "ids": []string{"msg1"}, "action": "archive",
	}); code != 200 {
		t.Fatalf("action code = %d", code)
	}
	_, body = doJSON(t, h, "GET", url, nil)
	if body["cached"] == true {
		t.Fatalf("body should have been invalidated: %v", body)
	}
	if n := countRequests(t, f, "/me/messages/msg1"); n != 2 {
		t.Fatalf("message fetches after invalidation = %d, want 2", n)
	}
}

func TestMailFoldersCache(t *testing.T) {
	testConfigDir(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)
	h := testHandler(s)
	f := newGraphFixture(t)
	f.mu.Lock()
	f.requests = nil
	f.mu.Unlock()

	url := "/api/mail/folders?account=" + acct.Email
	_, first := doJSON(t, h, "GET", url, nil)
	_, second := doJSON(t, h, "GET", url, nil)
	if first["cached"] != false || second["cached"] != true {
		t.Fatalf("folder caching = %v / %v", first["cached"], second["cached"])
	}
	if n := countRequests(t, f, "/mailFolders"); n != 1 {
		t.Fatalf("folder fetches = %d, want 1", n)
	}
}

func TestCalendarCacheFirstAndRefreshing(t *testing.T) {
	testConfigDir(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)
	h := testHandler(s)
	f := newGraphFixture(t)
	f.mu.Lock()
	f.requests = nil
	f.mu.Unlock()

	url := "/api/calendar?account=" + acct.Email + "&from=2026-02-01&to=2026-02-28"

	// First request populates the cache from the network.
	_, body := doJSON(t, h, "GET", url, nil)
	if body["cached"] != false || body["stale"] != false {
		t.Fatalf("first response = %v", body)
	}
	if n := countRequests(t, f, "/calendarView"); n != 1 {
		t.Fatalf("calendar fetches = %d, want 1", n)
	}

	// A fresh cache is served without touching the network.
	_, body = doJSON(t, h, "GET", url, nil)
	if body["cached"] != true || body["refreshing"] == true {
		t.Fatalf("fresh cache response = %v", body)
	}
	if n := countRequests(t, f, "/calendarView"); n != 1 {
		t.Fatalf("calendar fetches after cache hit = %d, want 1", n)
	}

	// A stale cache is served immediately with refreshing=true, and the
	// background refresh updates it.
	ageCache(t, s.calendarCachePath(acct.Key()))
	_, body = doJSON(t, h, "GET", url, nil)
	if body["cached"] != true || body["refreshing"] != true {
		t.Fatalf("stale response = %v", body)
	}
	testutil.WaitFor(t, 3*time.Second, "the background calendar refresh", func() bool {
		return countRequests(t, f, "/calendarView") >= 2 && !s.calendarRefreshing(acct.Key())
	})
	if n := countRequests(t, f, "/calendarView"); n != 2 {
		t.Fatalf("background refresh did not run (fetches = %d)", n)
	}

	// The refresh wrote a fresh cache: the next request is served instantly.
	_, body = doJSON(t, h, "GET", url, nil)
	if body["refreshing"] == true {
		t.Fatalf("cache was not refreshed: %v", body)
	}

	// Cached events outside the requested window are not returned.
	_, body = doJSON(t, h, "GET", "/api/calendar?account="+acct.Email+"&from=2026-02-10&to=2026-02-28", nil)
	if body["cached"] != true {
		t.Fatalf("narrow range should still use the cache: %v", body)
	}
	if n := len(body["events"].([]any)); n != 0 {
		t.Fatalf("out-of-range events returned: %v", body["events"])
	}

	// A range the cache does not cover still shows the stored events right away
	// (marked as refreshing) instead of leaving the calendar empty.
	_, body = doJSON(t, h, "GET", "/api/calendar?account="+acct.Email+"&from=2027-06-01&to=2027-06-30", nil)
	if body["cached"] != true || body["refreshing"] != true {
		t.Fatalf("uncovered range should serve cache + refresh: %v", body)
	}

	// With caching disabled the range comes from the network.
	if code, _ := doJSON(t, h, "PUT", "/api/settings", map[string]any{
		"mail": map[string]any{"cacheMinutes": 0},
	}); code != 200 {
		t.Fatalf("settings code = %d", code)
	}
	_, body = doJSON(t, h, "GET", url, nil)
	if body["cached"] == true {
		t.Fatalf("caching disabled should fetch live: %v", body)
	}
}
