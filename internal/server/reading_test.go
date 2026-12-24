package server

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"outlookgo/internal/config"
)

// mailbox serves fixed answers by path and records the requests.
func mailbox(t *testing.T, answers map[string]string) (*config.Account, http.Handler, *[]string) {
	t.Helper()
	testConfigDir(t)
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/v1.0")
		seen = append(seen, r.Method+" "+path+"?"+r.URL.RawQuery)
		if body, ok := answers[path]; ok {
			_, _ = io.WriteString(w, body)
			return
		}
		_, _ = io.WriteString(w, `{"value":[]}`)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("OUTLOOKGO_GRAPH_BASE", srv.URL+"/v1.0")
	acct := graphAccount()
	seedToken(t, acct)
	return &acct, testHandler(newTestServer(t, acct)), &seen
}

func TestPicturesInsideAMessageAreShown(t *testing.T) {
	acct, h, _ := mailbox(t, map[string]string{
		"/me/messages/m1": `{"id":"m1","hasAttachments":true,"body":{"contentType":"html",
			"content":"<img src=\"cid:logo@1\"><img src=\"cid:evil\"><img src=\"cid:gone\">"}}`,
		"/me/messages/m1/attachments": `{"value":[
			{"id":"a1","name":"logo.png","contentType":"image/png","size":4,"isInline":true},
			{"id":"a2","name":"x.png","contentType":"image/png\" onerror=\"alert(1)","size":4,"isInline":true},
			{"id":"a3","name":"huge.png","contentType":"image/png","size":99000000,"isInline":true},
			{"id":"a4","name":"report.pdf","contentType":"application/pdf","size":4}]}`,
		"/me/messages/m1/attachments/a1": `{"id":"a1","contentType":"image/png","contentId":"logo@1","contentBytes":"AAAA"}`,
		"/me/messages/m1/attachments/a2": `{"id":"a2","contentType":"image/png\" onerror=\"alert(1)","contentId":"evil","contentBytes":"AAAA"}`,
		"/me/messages/m1/attachments/a3": `{"id":"a3","contentType":"image/png","contentId":"gone","contentBytes":"AAAA"}`,
	})
	_, body := doJSON(t, h, "GET", "/api/mail/message?id=m1&account="+acct.Email, nil)
	html, _ := body["html"].(string)
	if !strings.Contains(html, `src="data:image/png;base64,AAAA"`) {
		t.Errorf("the embedded picture is missing: %s", html)
	}
	if strings.Contains(html, "onerror") || !strings.Contains(html, "cid:gone") {
		t.Errorf("unsafe type accepted or oversized picture loaded: %s", html)
	}
	if n := len(body["attachments"].([]any)); n != 4 {
		t.Errorf("attachments = %d", n)
	}
}

func TestMarkingReadKeepsTheOfflineCopy(t *testing.T) {
	acct, h, _ := mailbox(t, map[string]string{
		"/me/messages/m1": `{"id":"m1","subject":"Hi","isRead":false,"body":{"contentType":"text","content":"offline text"}}`,
	})
	url := "/api/mail/message?id=m1&account=" + acct.Email
	doJSON(t, h, "GET", url, nil)
	for _, tc := range []struct {
		action string
		cached bool
		read   bool
	}{{"read", true, true}, {"unread", true, false}, {"archive", false, false}} {
		if code, body := doJSON(t, h, "POST", "/api/mail/action", map[string]any{"account": acct.Email, "ids": []string{"m1"}, "action": tc.action}); code != 200 {
			t.Fatalf("%s: %d %v", tc.action, code, body)
		}
		_, body := doJSON(t, h, "GET", url, nil)
		if cached, _ := body["cached"].(bool); cached != tc.cached || body["read"] != tc.read || body["text"] != "offline text" {
			t.Errorf("after %s: %v", tc.action, body)
		}
	}
}

func TestSuggestionsIncludePeopleTheUserWritesTo(t *testing.T) {
	acct, h, seen := mailbox(t, map[string]string{
		"/me/mailFolders/sentitems/messages": `{"value":[{"id":"s1","receivedDateTime":"2026-01-02T03:04:05Z",
			"toRecipients":[{"emailAddress":{"name":"Carol","address":"carol@example.com"}}],
			"ccRecipients":[{"emailAddress":{"address":"carl@example.com"}}]}]}`,
	})
	_, body := doJSON(t, h, "GET", "/api/contacts/suggest?q=car&account="+acct.Email, nil)
	if got := fmt.Sprint(body["suggestions"]); !strings.Contains(got, "carol@example.com") || !strings.Contains(got, "carl@example.com") {
		t.Errorf("suggestions = %s", got)
	}
	for _, r := range *seen {
		if strings.Contains(r, "/messages") && (!strings.Contains(r, "toRecipients") || strings.Contains(r, "bodyPreview")) {
			t.Errorf("request must ask for the recipients only: %s", r)
		}
	}
}

func TestOneEventIsReadWithItsWholeDescription(t *testing.T) {
	acct, h, _ := mailbox(t, map[string]string{
		"/me/events/e1": `{"id":"e1","subject":"Review","bodyPreview":"First","body":{"contentType":"html","content":"<p>First</p><p>and last</p>"},
			"start":{"dateTime":"2026-02-03T15:00:00","timeZone":"UTC"},"end":{"dateTime":"2026-02-03T16:00:00","timeZone":"UTC"}}`,
	})
	code, body := doJSON(t, h, "GET", "/api/calendar/events?id=e1&account="+acct.Email, nil)
	if code != 200 || body["subject"] != "Review" || body["body"] != "<p>First</p><p>and last</p>" || body["bodyIsHtml"] != true {
		t.Errorf("event = %d %v", code, body)
	}
	if code, _ := doJSON(t, h, "GET", "/api/calendar/events?account="+acct.Email, nil); code != 400 {
		t.Errorf("without an id = %d, want 400", code)
	}
}
