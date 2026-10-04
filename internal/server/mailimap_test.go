package server

import (
	"net/http"
	"strings"
	"testing"
)

func TestMailActionIMAPEdgeCases(t *testing.T) {
	testConfigDir(t)
	acct, _ := imapAccount(t)
	s := newTestServer(t, acct)
	h := testHandler(s)

	// Invalid attachment index / UIDs (before any message is moved).
	rec := doRaw(t, h, "GET", "/api/mail/attachment?account="+acct.Email+"&id=1&attId=9")
	if rec.Code != http.StatusNotFound {
		t.Errorf("bad attachment index code = %d", rec.Code)
	}
	rec = doRaw(t, h, "GET", "/api/mail/attachment?account="+acct.Email+"&id=abc&attId=0")
	if rec.Code != http.StatusBadRequest {
		t.Errorf("bad UID code = %d", rec.Code)
	}
	rec = doRaw(t, h, "GET", "/api/mail/message?account="+acct.Email+"&id=abc")
	if rec.Code != http.StatusBadRequest {
		t.Errorf("bad detail UID code = %d", rec.Code)
	}
	rec = doRaw(t, h, "GET", "/api/mail/attachments?account="+acct.Email+"&id=abc")
	if rec.Code != http.StatusBadRequest {
		t.Errorf("bad attachments UID code = %d", rec.Code)
	}

	// Unknown action.
	if code, _ := doJSON(t, h, "POST", "/api/mail/action", map[string]any{
		"account": acct.Email, "ids": []string{"1"}, "action": "bogus",
	}); code != http.StatusBadGateway {
		t.Errorf("bogus action code = %d", code)
	}

	// Move without destination.
	if code, _ := doJSON(t, h, "POST", "/api/mail/action", map[string]any{
		"account": acct.Email, "folder": "INBOX", "ids": []string{"1"}, "action": "move",
	}); code != http.StatusBadGateway {
		t.Errorf("move without dest code = %d", code)
	}

	// Junk uses the \Junk special-use folder.
	if code, _ := doJSON(t, h, "POST", "/api/mail/action", map[string]any{
		"account": acct.Email, "folder": "INBOX", "ids": []string{"1"}, "action": "junk",
	}); code != 200 {
		t.Errorf("junk code = %d", code)
	}
	_, body := doJSON(t, h, "GET", "/api/mail/messages?account="+acct.Email+"&folder=Junk", nil)
	if len(body["messages"].([]any)) != 1 {
		t.Errorf("junk messages = %v", body["messages"])
	}
}

func TestServeStaticContentTypes(t *testing.T) {
	testConfigDir(t)
	s := newTestServer(t)
	for _, tc := range []struct{ path, want string }{
		{"/app.css", "text/css"},
		{"/app.js", "text/javascript"},
	} {
		rec := doRaw(t, testHandler(s), "GET", tc.path)
		if !strings.Contains(rec.Header().Get("Content-Type"), tc.want) {
			t.Errorf("%s content type = %q", tc.path, rec.Header().Get("Content-Type"))
		}
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s cache control = %q", tc.path, rec.Header().Get("Cache-Control"))
		}
	}
}
