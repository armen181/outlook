package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSchemeHandlerServesUIAndAPI(t *testing.T) {
	testConfigDir(t)
	newGraphFixture(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)
	handler := s.SchemeHandler(context.Background())

	type reply struct {
		status int
		mime   string
		body   []byte
	}
	call := func(method, uri string, body []byte) reply {
		var got reply
		done := make(chan struct{})
		handler(method, uri, body, func(status int, header http.Header, data []byte) {
			got = reply{status, header.Get("Content-Type"), data}
			close(done)
		})
		<-done
		return got
	}

	// The UI itself.
	page := call("GET", "outlookgo://app/index.html", nil)
	if page.status != 200 || !strings.Contains(string(page.body), "Outlook Go") {
		t.Fatalf("index = %d %q", page.status, firstN(string(page.body), 60))
	}
	if !strings.Contains(page.mime, "text/html") {
		t.Errorf("mime = %q", page.mime)
	}

	// Static assets.
	js := call("GET", "outlookgo://app/app.js", nil)
	if js.status != 200 || !strings.Contains(js.mime, "javascript") {
		t.Fatalf("app.js = %d %q", js.status, js.mime)
	}

	// The API, answered in-process (the session token is injected).
	session := call("GET", "outlookgo://app/api/session", nil)
	if session.status != 200 {
		t.Fatalf("session = %d", session.status)
	}
	var sess map[string]any
	if err := json.Unmarshal(session.body, &sess); err != nil {
		t.Fatal(err)
	}
	if sess["token"] == nil {
		t.Fatalf("session payload = %v", sess)
	}

	folders := call("GET", "outlookgo://app/api/mail/folders?account="+acct.Email, nil)
	if folders.status != 200 || !strings.Contains(string(folders.body), "Inbox") {
		t.Fatalf("folders = %d %s", folders.status, firstN(string(folders.body), 80))
	}

	// POST bodies reach the handlers (compose/actions go through here).
	action := call("POST", "outlookgo://app/api/mail/action",
		[]byte(`{"account":"`+acct.Email+`","folder":"inbox","ids":["msg1"],"action":"read"}`))
	if action.status != 200 {
		t.Fatalf("action = %d %s", action.status, firstN(string(action.body), 80))
	}

	// Recipient autocomplete (compose) goes through the same scheme.
	// compare with a direct in-process call
	direct := httptest.NewRecorder()
	dreq := httptest.NewRequest("GET", "/api/contacts/suggest?account="+acct.Email+"&q=bo", nil)
	dreq.Host = "127.0.0.1:8484"
	dreq.Header.Set("X-Auth-Token", s.SessionToken())
	s.Handler().ServeHTTP(direct, dreq)
	t.Logf("direct suggest = %d %s", direct.Code, firstN(direct.Body.String(), 120))

	suggest := call("GET", "outlookgo://app/api/contacts/suggest?account="+acct.Email+"&q=bo", nil)
	if suggest.status != 200 || !strings.Contains(string(suggest.body), "bob@example.com") {
		t.Fatalf("suggest = %d %s", suggest.status, firstN(string(suggest.body), 120))
	}

	// Unknown assets 404.
	if missing := call("GET", "outlookgo://app/nope.css", nil); missing.status != 404 {
		t.Fatalf("missing asset = %d", missing.status)
	}
}

func firstN(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
