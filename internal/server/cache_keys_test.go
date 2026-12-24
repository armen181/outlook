package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCacheNames(t *testing.T) {
	// Graph ids are case-sensitive: these are two different messages.
	if bodyCacheName("a@b.c", "AAMkAbC=") == bodyCacheName("a@b.c", "AAMkaBc=") {
		t.Error("ids that differ only by case share one cache file")
	}
	if cacheName("messages", "a@b.c", "x", "yz") == cacheName("messages", "a@b.c", "xy", "z") {
		t.Error("different keys share one cache file")
	}
	long := cacheName("messages", "alice@example.com", "inbox", "cursor", "https://graph.microsoft.com/v1.0/"+strings.Repeat("x", 4000))
	if len(long) > 120 {
		t.Errorf("name is %d bytes long", len(long))
	}
	if strings.Contains(long, "alice") {
		t.Errorf("name %q exposes the address", long)
	}
}

func TestListCacheInvalidatedByActions(t *testing.T) {
	testConfigDir(t)
	acct := graphAccount()
	seedToken(t, acct)
	h := testHandler(newTestServer(t, acct))
	newGraphFixture(t)
	url := "/api/mail/messages?account=" + acct.Email + "&folder=inbox&top=60"
	folders := "/api/mail/folders?account=" + acct.Email

	for _, action := range []string{"read", "delete", "archive"} {
		doJSON(t, h, "GET", url, nil)
		doJSON(t, h, "GET", folders, nil)
		if code, body := doJSON(t, h, "POST", "/api/mail/action", map[string]any{
			"account": acct.Email, "folder": "inbox", "ids": []string{"msg1"}, "action": action,
		}); code != 200 {
			t.Fatalf("%s: %d %v", action, code, body)
		}
		if _, body := doJSON(t, h, "GET", url, nil); body["cached"] != false {
			t.Errorf("%s: the old message list is still served", action)
		}
		if _, body := doJSON(t, h, "GET", folders, nil); body["cached"] != false {
			t.Errorf("%s: the old unread counts are still served", action)
		}
	}
}

func TestLogoutRemovesOnlyThatAccountsCache(t *testing.T) {
	testConfigDir(t)
	alice, bob := graphAccount(), graphAccount()
	bob.Name, bob.Email = "other", "alice@example.com.au"
	seedToken(t, alice)
	seedToken(t, bob)
	s := newTestServer(t, alice, bob)
	h := testHandler(s)
	newGraphFixture(t)
	fill := func(email string) {
		for _, path := range []string{"/api/mail/folders?", "/api/mail/messages?folder=inbox&", "/api/mail/message?id=msg1&", "/api/calendar?from=2026-02-01&to=2026-02-28&"} {
			if code, body := doJSON(t, h, "GET", path+"account="+email, nil); code != 200 {
				t.Fatalf("%s: %d %v", path, code, body)
			}
		}
	}
	fill(alice.Email)
	before, _ := os.ReadDir(s.cacheDir)
	fill(bob.Email)
	if code, body := doJSON(t, h, "POST", "/api/auth/logout", map[string]any{"email": alice.Email}); code != 200 {
		t.Fatalf("logout: %d %v", code, body)
	}
	after, _ := os.ReadDir(s.cacheDir)
	if len(after) != len(before) {
		t.Errorf("cache files after signing one of two accounts out = %d, want %d", len(after), len(before))
	}
	if _, err := s.loadCalendarCache(bob.Key()); err != nil {
		t.Errorf("the other account lost its calendar: %v", err)
	}
	if _, err := s.loadCalendarCache(alice.Key()); err == nil {
		t.Error("the signed-out account's calendar is still on disk")
	}
}

func TestPruneCache(t *testing.T) {
	testConfigDir(t)
	s := newTestServer(t)
	if err := os.MkdirAll(s.cacheDir, 0o700); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-40 * 24 * time.Hour)
	write := func(name string, mod time.Time) string {
		p := filepath.Join(s.cacheDir, name+".json")
		if err := os.WriteFile(p, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, mod, mod); err != nil {
			t.Fatal(err)
		}
		return p
	}
	for _, tc := range []struct {
		name string
		mod  time.Time
		keep bool
	}{
		{bodyCacheName("a@b.c", "fresh"), time.Now(), true},
		{bodyCacheName("a@b.c", "expired"), old, false},
		{cacheName("folders", "a@b.c"), time.Now(), true},
		{cacheName("messages", "a@b.c", "inbox"), old, false},
		{"calendar-a@b.c", time.Now(), true},
		// Files written by earlier versions can never be read again.
		{"messages-1a2b3c4d5e6f-a_b.c-9f86d081884c-inbox", time.Now(), false},
		{"msgv2-1a2b3c4d5e6f-a_b.c-9f86d081884c-aamk", time.Now(), false},
	} {
		p := write(tc.name, tc.mod)
		s.pruneMailCache()
		if _, err := os.Stat(p); (err == nil) != tc.keep {
			t.Errorf("%s: kept = %v, want %v", tc.name, err == nil, tc.keep)
		}
	}
}
