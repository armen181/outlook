package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"outlookgo/internal/config"
	"outlookgo/internal/graph"
)

func calendarTestSetup(t *testing.T) *graphMock {
	t.Helper()
	testEnv(t)
	mock := newGraphMock(t)
	acct := config.Account{Name: "work", Email: "alice@example.com", Protocol: config.ProtocolGraph, AuthMethod: config.AuthOAuth, Tenant: "consumers"}
	seedAccount(t, acct)
	seedToken(t, acct)
	return mock
}

func TestCalendarsCLI(t *testing.T) {
	calendarTestSetup(t)

	out, err := captureStdout(t, func() error { return cmdCalendars(nil) })
	if err != nil || !strings.Contains(out, "Calendar") {
		t.Fatalf("out=%q err=%v", out, err)
	}

	out, err = captureStdout(t, func() error { return cmdCalendars([]string{"--json"}) })
	if err != nil || !strings.Contains(out, `"cal1"`) {
		t.Fatalf("json out=%q err=%v", out, err)
	}
}

func TestEventsCLI(t *testing.T) {
	mock := calendarTestSetup(t)

	out, err := captureStdout(t, func() error { return cmdEvents([]string{"--from", "2026-02-01", "--to", "2026-03-01"}) })
	if err != nil || !strings.Contains(out, "Standup") || !strings.Contains(out, "Room 1") {
		t.Fatalf("out=%q err=%v", out, err)
	}
	_, path, query, _ := mock.request()
	if path != "/v1.0/me/calendarView" {
		t.Errorf("path = %s", path)
	}
	from, err := graph.ParseWhen("2026-02-01", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if want := "startDateTime=" + url.QueryEscape(from.UTC().Format(time.RFC3339)); !strings.Contains(query, want) {
		t.Errorf("query %q missing %q", query, want)
	}

	// Default range works too.
	if _, err := captureStdout(t, func() error { return cmdEvents(nil) }); err != nil {
		t.Fatal(err)
	}

	if _, err := captureStdout(t, func() error { return cmdEvents([]string{"--from", "2026-02-01", "--to", "2026-01-01"}) }); err == nil {
		t.Error("expected error when --to is before --from")
	}
	if _, err := captureStdout(t, func() error { return cmdEvents([]string{"--from", "nonsense"}) }); err == nil {
		t.Error("expected error for bad --from")
	}
}

func TestEventNewCLI(t *testing.T) {
	mock := calendarTestSetup(t)

	out, err := captureStdout(t, func() error {
		return cmdEventNew([]string{"--subject", "Lunch", "--start", "2026-02-01 12:00", "--location", "Cafe", "--attendees", "bob@example.com"})
	})
	if err != nil || !strings.Contains(out, "Created event") {
		t.Fatalf("out=%q err=%v", out, err)
	}
	method, path, _, body := mock.request()
	if method != http.MethodPost || path != "/v1.0/me/events" {
		t.Fatalf("request = %s %s", method, path)
	}
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatal(err)
	}
	if payload["subject"] != "Lunch" || payload["location"] == nil {
		t.Errorf("payload = %v", payload)
	}

	if _, err := captureStdout(t, func() error { return cmdEventNew([]string{"--subject", "x"}) }); err == nil {
		t.Error("expected error without --start")
	}
	if _, err := captureStdout(t, func() error {
		return cmdEventNew([]string{"--subject", "x", "--start", "2026-02-01 12:00", "--end", "2026-02-01 11:00"})
	}); err == nil {
		t.Error("expected error when end is before start")
	}
}

func TestEventUpdateCLI(t *testing.T) {
	mock := calendarTestSetup(t)

	out, err := captureStdout(t, func() error { return cmdEventUpdate([]string{"ev1", "--subject", "Brunch"}) })
	if err != nil || !strings.Contains(out, "Updated event") {
		t.Fatalf("out=%q err=%v", out, err)
	}
	method, path, _, body := mock.request()
	if method != http.MethodPatch || path != "/v1.0/me/events/ev1" {
		t.Fatalf("request = %s %s", method, path)
	}
	if !strings.Contains(string(body), `"subject":"Brunch"`) {
		t.Errorf("body = %s", body)
	}

	if _, err := captureStdout(t, func() error { return cmdEventUpdate([]string{"ev1"}) }); err == nil {
		t.Error("expected error with no fields to update")
	}
	if _, err := captureStdout(t, func() error { return cmdEventUpdate(nil) }); err == nil {
		t.Error("expected usage error without id")
	}
}

func TestEventRmCLI(t *testing.T) {
	mock := calendarTestSetup(t)

	out, err := captureStdout(t, func() error { return cmdEventRm([]string{"ev1"}) })
	if err != nil || !strings.Contains(out, "deleted") {
		t.Fatalf("out=%q err=%v", out, err)
	}
	if method, path, _, _ := mock.request(); method != http.MethodDelete || path != "/v1.0/me/events/ev1" {
		t.Errorf("request = %s %s", method, path)
	}
	if _, err := captureStdout(t, func() error { return cmdEventRm(nil) }); err == nil {
		t.Error("expected usage error")
	}
}

func TestEventRespondCLI(t *testing.T) {
	mock := calendarTestSetup(t)

	out, err := captureStdout(t, func() error { return cmdEventRespond([]string{"ev1", "--accept"}) })
	if err != nil || !strings.Contains(out, "accept") {
		t.Fatalf("out=%q err=%v", out, err)
	}
	if _, path, _, _ := mock.request(); !strings.HasSuffix(path, "/accept") {
		t.Errorf("path = %s", path)
	}

	if _, err := captureStdout(t, func() error { return cmdEventRespond([]string{"ev1", "--decline"}) }); err != nil {
		t.Fatal(err)
	}
	if _, path, _, _ := mock.request(); !strings.HasSuffix(path, "/decline") {
		t.Errorf("path = %s", path)
	}
	if _, err := captureStdout(t, func() error { return cmdEventRespond([]string{"ev1", "--tentative"}) }); err != nil {
		t.Fatal(err)
	}
	if _, path, _, _ := mock.request(); !strings.HasSuffix(path, "/tentativelyAccept") {
		t.Errorf("path = %s", path)
	}

	if _, err := captureStdout(t, func() error { return cmdEventRespond([]string{"ev1"}) }); err == nil {
		t.Error("expected error without a response flag")
	}
	if _, err := captureStdout(t, func() error { return cmdEventRespond([]string{"ev1", "--accept", "--decline"}) }); err == nil {
		t.Error("expected error with two response flags")
	}
}

func TestCalendarCommandsRejectIMAPAccounts(t *testing.T) {
	testEnv(t)
	acct := config.Account{Name: "gmail", Email: "bob@gmail.com", Protocol: config.ProtocolIMAP, AuthMethod: config.AuthPassword}
	seedAccount(t, acct)

	cases := []struct {
		name string
		fn   func() error
	}{
		{"calendars", func() error { return cmdCalendars(nil) }},
		{"events", func() error { return cmdEvents(nil) }},
		{"event-new", func() error { return cmdEventNew([]string{"--subject", "x", "--start", "12:00"}) }},
		{"event-rm", func() error { return cmdEventRm([]string{"1"}) }},
		{"event-respond", func() error { return cmdEventRespond([]string{"1", "--accept"}) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := captureStdout(t, tc.fn)
			if err == nil || !strings.Contains(err.Error(), "Microsoft Graph account") {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestServeStartsWithNoAccounts(t *testing.T) {
	testEnv(t)
	var buf strings.Builder
	srv, url, err := startServe(serveOptions{addr: "127.0.0.1:0", noBrowser: true}, &buf)
	if err != nil {
		t.Fatalf("startServe: %v", err)
	}
	if srv == nil {
		t.Fatal("no server returned")
	}
	if !strings.Contains(buf.String(), "sign-in page") {
		t.Errorf("output = %q", buf.String())
	}
	if url != "http://127.0.0.1:0" {
		t.Errorf("url = %q", url)
	}
}

func TestServeRemoteAddressWarning(t *testing.T) {
	testEnv(t)
	var buf strings.Builder
	if _, _, err := startServe(serveOptions{addr: "0.0.0.0:9999", noBrowser: true}, &buf); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "warning") {
		t.Errorf("output = %q", buf.String())
	}
}

func TestIsLoopbackAddr(t *testing.T) {
	cases := map[string]bool{
		"127.0.0.1:8484": true,
		"localhost:8484": true,
		"[::1]:8484":     true,
		":8484":          false,
		"0.0.0.0:8484":   false,
		"192.168.1.5:80": false,
	}
	for addr, want := range cases {
		if got := isLoopbackAddr(addr); got != want {
			t.Errorf("isLoopbackAddr(%q) = %v, want %v", addr, got, want)
		}
	}
}
