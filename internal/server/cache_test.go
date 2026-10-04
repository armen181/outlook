package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// countRequests returns how many recorded upstream GET requests match a path
// suffix (POST/PATCH actions on the same path are not counted).
func countRequests(t *testing.T, f *graphFixture, suffix string) int {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, r := range f.requests {
		if r.Method == "GET" && strings.HasSuffix(r.Path, suffix) {
			n++
		}
	}
	return n
}

// ageCache rewrites a cache file's timestamp so it counts as stale.
func ageCache(t *testing.T, path string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var env map[string]any
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatal(err)
	}
	env["updated"] = time.Now().Add(-10 * time.Minute).Format(time.RFC3339Nano)
	raw, _ = json.Marshal(env)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestMailListCacheAvoidsRepeatedFetches(t *testing.T) {
	dir := testConfigDir(t)
	newGraphFixture(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)
	h := testHandler(s)
	f := newGraphFixture(t)
	f.mu.Lock()
	f.requests = nil
	f.mu.Unlock()

	url := "/api/mail/messages?account=" + acct.Email + "&folder=inbox&top=60"

	// First call: fresh from the server.
	_, body := doJSON(t, h, "GET", url, nil)
	if body["cached"] != false || body["stale"] != false {
		t.Fatalf("first response = %v", body)
	}
	if n := countRequests(t, f, "/messages"); n != 1 {
		t.Fatalf("upstream calls = %d, want 1", n)
	}

	// Second call within the cache window: served from disk, no upstream call.
	_, body = doJSON(t, h, "GET", url, nil)
	if body["cached"] != true {
		t.Fatalf("second response should be cached: %v", body)
	}
	if n := countRequests(t, f, "/messages"); n != 1 {
		t.Fatalf("upstream calls after cache hit = %d, want 1", n)
	}
	if list, _ := body["messages"].([]any); len(list) != 1 {
		t.Fatalf("cached messages = %v", body["messages"])
	}

	// An explicit refresh bypasses the cache.
	_, body = doJSON(t, h, "GET", url+"&refresh=1", nil)
	if body["cached"] != false {
		t.Fatalf("refresh response = %v", body)
	}
	if n := countRequests(t, f, "/messages"); n != 2 {
		t.Fatalf("upstream calls after refresh = %d, want 2", n)
	}

	// The cache file lives in the cache directory.
	matches, _ := filepath.Glob(dir + "/cache/messages-*")
	if len(matches) == 0 {
		t.Fatalf("no message cache written in %s/cache", dir)
	}
}

func TestMailCacheDisabledFetchesEveryTime(t *testing.T) {
	testConfigDir(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)
	h := testHandler(s)
	f := newGraphFixture(t)
	f.mu.Lock()
	f.requests = nil
	f.mu.Unlock()

	if code, _ := doJSON(t, h, "PUT", "/api/settings", map[string]any{
		"mail": map[string]any{"cacheMinutes": 0},
	}); code != 200 {
		t.Fatalf("settings code = %d", code)
	}

	url := "/api/mail/messages?account=" + acct.Email + "&folder=inbox&top=60"
	doJSON(t, h, "GET", url, nil)
	doJSON(t, h, "GET", url, nil)
	if n := countRequests(t, f, "/messages"); n != 2 {
		t.Fatalf("upstream calls with caching off = %d, want 2", n)
	}
}

func TestMailCacheServesStaleCopyWhenOffline(t *testing.T) {
	testConfigDir(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)
	h := testHandler(s)
	f := newGraphFixture(t)

	url := "/api/mail/messages?account=" + acct.Email + "&folder=inbox&top=60"
	if _, body := doJSON(t, h, "GET", url, nil); body["cached"] != false {
		t.Fatalf("priming response = %v", body)
	}
	ageCache(t, s.mailCachePath(cacheName("messages", acct.Key(), "inbox", "false", "60")))

	// The mailbox goes away.
	f.server.Close()

	code, body := doJSON(t, h, "GET", url, nil)
	if code != 200 {
		t.Fatalf("offline response code = %d", code)
	}
	if body["stale"] != true || body["cached"] != true {
		t.Fatalf("offline response = %v", body)
	}
	if list, _ := body["messages"].([]any); len(list) != 1 {
		t.Fatalf("stale messages = %v", body["messages"])
	}
}

func TestMailCacheExpiresWithTTL(t *testing.T) {
	testConfigDir(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)
	h := testHandler(s)
	f := newGraphFixture(t)

	url := "/api/mail/messages?account=" + acct.Email + "&folder=inbox&top=60"
	doJSON(t, h, "GET", url, nil)

	// Age the cached entry past the freshness window (default 5 minutes) by
	// rewriting its timestamp.
	p := s.mailCachePath(cacheName("messages", acct.Key(), "inbox", "false", "60"))
	if p == "" {
		t.Fatal("no cache path")
	}
	ageCache(t, p)

	_, body := doJSON(t, h, "GET", url, nil)
	if body["cached"] != false {
		t.Fatalf("expired cache should refetch: %v", body)
	}
	_ = f
}
