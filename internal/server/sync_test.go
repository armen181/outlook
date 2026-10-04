package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"outlookgo/internal/testutil"
	"strings"
	"testing"
	"time"
)

func TestBackgroundSyncCachesCalendar(t *testing.T) {
	dir := testConfigDir(t)
	newGraphFixture(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)

	// Direct sync pass.
	s.syncAllCalendars(context.Background())
	cachePath := dir + "/cache/calendar-" + acct.Key() + ".json"
	data, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatalf("cache not written: %v", err)
	}
	var cache calendarCache
	if err := json.Unmarshal(data, &cache); err != nil {
		t.Fatal(err)
	}
	if len(cache.Events) != 1 || cache.Events[0].Subject != "Standup" {
		t.Fatalf("cache = %+v", cache)
	}

	// Background loop ticks and exits on cancel.
	s.SetSyncInterval(5 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	done := make(chan struct{})
	go func() { s.backgroundSync(ctx); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("backgroundSync did not stop on context cancel")
	}
}

func TestRunServesAndShutsDown(t *testing.T) {
	testConfigDir(t)
	newGraphFixture(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)

	// Reserve a port, then let Run bind it.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx, addr) }()

	// Wait for the server to accept connections.
	testutil.WaitFor(t, 5*time.Second, "the server to accept connections", func() bool {
		resp, err := http.Get("http://" + addr + "/api/accounts")
		if err != nil {
			return false
		}
		resp.Body.Close()
		return true
	})

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run returned error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not shut down")
	}
}

func TestRunBindError(t *testing.T) {
	testConfigDir(t)
	s := newTestServer(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if err := s.Run(context.Background(), ln.Addr().String()); err == nil {
		t.Fatal("expected bind error for an occupied address")
	}
}

func TestNoAccountsAndUnsignedIn(t *testing.T) {
	testConfigDir(t)
	s := newTestServer(t)

	code, body := doJSON(t, testHandler(s), "GET", "/api/mail/folders", nil)
	if code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(body["error"]), "no accounts") {
		t.Fatalf("code=%d body=%v", code, body)
	}

	acct := graphAccount()
	s = newTestServer(t, acct)
	code, body = doJSON(t, testHandler(s), "GET", "/api/mail/folders?account="+acct.Email, nil)
	if code != http.StatusBadGateway || !strings.Contains(fmt.Sprint(body["error"]), "not signed in") {
		t.Fatalf("code=%d body=%v", code, body)
	}
}
