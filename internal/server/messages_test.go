package server

import (
	"net/http"
	"outlookgo/internal/config"
	"strings"
	"testing"
)

func TestStaticUI(t *testing.T) {
	testConfigDir(t)
	s := newTestServer(t)

	rec := doRaw(t, testHandler(s), "GET", "/")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Outlook Go") {
		t.Fatalf("index: code=%d len=%d", rec.Code, rec.Body.Len())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Errorf("content type = %q", ct)
	}
	for _, asset := range []string{"/app.css", "/app.js"} {
		rec = doRaw(t, testHandler(s), "GET", asset)
		if rec.Code != 200 || rec.Body.Len() == 0 {
			t.Errorf("%s: code=%d", asset, rec.Code)
		}
	}
	// SPA fallback.
	rec = doRaw(t, testHandler(s), "GET", "/some/deep/route")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Outlook Go") {
		t.Errorf("fallback: code=%d", rec.Code)
	}
}

func TestAccountsEndpoint(t *testing.T) {
	testConfigDir(t)
	graph := graphAccount()
	imap := config.Account{Name: "gmail", Email: "bob@gmail.com", Protocol: config.ProtocolIMAP, AuthMethod: config.AuthPassword}
	newGraphFixture(t)
	seedToken(t, graph)
	s := newTestServer(t, graph, imap)

	code, body := doJSON(t, testHandler(s), "GET", "/api/accounts", nil)
	if code != 200 {
		t.Fatalf("code = %d body=%v", code, body)
	}
	accounts := body["accounts"].([]any)
	if len(accounts) != 2 {
		t.Fatalf("accounts = %v", accounts)
	}
	first := accounts[0].(map[string]any)
	if first["signedIn"] != true || first["protocol"] != "graph" || first["default"] != true {
		t.Errorf("first = %v", first)
	}
	second := accounts[1].(map[string]any)
	if second["signedIn"] != false {
		t.Errorf("second = %v", second)
	}
}

func TestFoldersMessagesAndDetailGraph(t *testing.T) {
	testConfigDir(t)
	fx := newGraphFixture(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)

	code, body := doJSON(t, testHandler(s), "GET", "/api/mail/folders?account="+acct.Email, nil)
	if code != 200 || len(body["folders"].([]any)) != 2 {
		t.Fatalf("folders code=%d body=%v", code, body)
	}
	if n := countRequests(t, fx, "/v1.0/me/mailFolders"); n != 1 {
		t.Errorf("folder list requests = %d, want 1", n)
	}

	code, body = doJSON(t, testHandler(s), "GET", "/api/mail/messages?account="+acct.Email+"&folder=inbox&unread=1", nil)
	if code != 200 {
		t.Fatalf("messages code=%d body=%v", code, body)
	}
	msgs := body["messages"].([]any)
	if len(msgs) != 1 {
		t.Fatalf("messages = %v", msgs)
	}
	m := msgs[0].(map[string]any)
	if m["subject"] != "Quarterly report" || m["read"] != false || m["hasAttachments"] != true {
		t.Errorf("message = %v", m)
	}
	if q := fx.last().Query; !strings.Contains(q, "%24filter=isRead+eq+false") {
		t.Errorf("query = %s", q)
	}

	// Search goes through the mailbox-wide search endpoint.
	code, _ = doJSON(t, testHandler(s), "GET", "/api/mail/messages?account="+acct.Email+"&search=report", nil)
	if code != 200 || !strings.Contains(fx.last().Query, "%24search=%22report%22") {
		t.Errorf("search query = %s", fx.last().Query)
	}

	code, body = doJSON(t, testHandler(s), "GET", "/api/mail/message?account="+acct.Email+"&id=msg1", nil)
	if code != 200 {
		t.Fatalf("detail code=%d", code)
	}
	if body["subject"] != "Quarterly report" || !strings.Contains(body["html"].(string), "<b>Alice</b>") {
		t.Errorf("detail = %v", body)
	}
	atts := body["attachments"].([]any)
	if len(atts) != 1 || atts[0].(map[string]any)["name"] != "report.txt" {
		t.Errorf("attachments = %v", atts)
	}
}

func TestErrorPaths(t *testing.T) {
	testConfigDir(t)
	newGraphFixture(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)

	if code, _ := doJSON(t, testHandler(s), "GET", "/api/mail/messages?account=nobody@example.com", nil); code != http.StatusBadRequest {
		t.Errorf("unknown account code = %d", code)
	}
	if code, _ := doJSON(t, testHandler(s), "GET", "/api/mail/message?account="+acct.Email, nil); code != http.StatusBadRequest {
		t.Errorf("missing id code = %d", code)
	}
	if code, _ := doJSON(t, testHandler(s), "GET", "/api/mail/action", nil); code != http.StatusMethodNotAllowed {
		t.Errorf("GET action code = %d", code)
	}
	if code, _ := doJSON(t, testHandler(s), "GET", "/api/calendar?account="+acct.Email+"&from=2026-01-02&to=2026-01-01", nil); code != http.StatusBadRequest {
		t.Errorf("bad range code = %d", code)
	}
}
