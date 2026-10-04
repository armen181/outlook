package server

import (
	"net/url"
	"strings"
	"testing"
)

func TestMessagesPagingWithCursor(t *testing.T) {
	testConfigDir(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)
	h := testHandler(s)
	f := newGraphFixture(t)
	f.mu.Lock()
	f.requests = nil
	f.mu.Unlock()

	// First page carries a cursor for the next one.
	_, body := doJSON(t, h, "GET", "/api/mail/messages?account="+acct.Email+"&folder=inbox&top=60", nil)
	msgs, _ := body["messages"].([]any)
	if len(msgs) != 1 || msgs[0].(map[string]any)["id"] != "msg1" {
		t.Fatalf("first page = %v", body["messages"])
	}
	next, _ := body["next"].(string)
	if next == "" {
		t.Fatalf("expected a paging cursor, got %v", body)
	}

	// Following the cursor returns the next page.
	_, body = doJSON(t, h, "GET", "/api/mail/messages?account="+acct.Email+"&folder=inbox&top=60&cursor="+url.QueryEscape(next), nil)
	msgs, _ = body["messages"].([]any)
	if len(msgs) != 1 || msgs[0].(map[string]any)["id"] != "msg2" {
		t.Fatalf("second page = %v", body["messages"])
	}
	if body["next"] != "" {
		t.Errorf("last page must not carry a cursor: %v", body["next"])
	}
	if last := f.last(); !strings.Contains(last.Query, "skiptoken=") {
		t.Errorf("cursor was not followed upstream: %s", last.Query)
	}
}

func TestMessagesCursorFromForeignHostIsRejected(t *testing.T) {
	testConfigDir(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)
	h := testHandler(s)

	code, _ := doJSON(t, h, "GET",
		"/api/mail/messages?account="+acct.Email+"&folder=inbox&cursor="+url.QueryEscape("https://evil.example/v1.0/me/messages"), nil)
	if code == 200 {
		t.Fatal("a cursor pointing at another host must be rejected")
	}
}

func TestContactSuggest(t *testing.T) {
	testConfigDir(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)
	h := testHandler(s)
	newGraphFixture(t)

	// The fixture's messages contain bob@example.com; the address book is built
	// from the mailbox itself (no extra scopes).
	_, body := doJSON(t, h, "GET", "/api/contacts/suggest?account="+acct.Email+"&q=bo", nil)
	items, _ := body["suggestions"].([]any)
	if len(items) == 0 {
		t.Fatalf("no suggestions for 'bo': %v", body)
	}
	first := items[0].(map[string]any)
	if first["address"] != "bob@example.com" {
		t.Fatalf("first suggestion = %v", first)
	}

	// Short queries and non-matching ones return nothing.
	_, body = doJSON(t, h, "GET", "/api/contacts/suggest?account="+acct.Email+"&q=b", nil)
	if n := len(body["suggestions"].([]any)); n != 0 {
		t.Errorf("one-letter query should not suggest: %v", body)
	}
	_, body = doJSON(t, h, "GET", "/api/contacts/suggest?account="+acct.Email+"&q=zzz", nil)
	if n := len(body["suggestions"].([]any)); n != 0 {
		t.Errorf("unmatched query should not suggest: %v", body)
	}
}
