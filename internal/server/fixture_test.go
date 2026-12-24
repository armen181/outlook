package server

import (
	"crypto/tls"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"outlookgo/internal/testutil"
	"strings"
	"sync"
	"testing"
)

var testCert tls.Certificate

// TestMain installs a trusted certificate so IMAP-over-TLS tests work.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "outlookgo-server-cert")
	if err != nil {
		panic(err)
	}
	cert, path, err := testutil.CertFor(dir)
	if err != nil {
		panic(err)
	}
	testCert = cert
	os.Setenv("SSL_CERT_FILE", path)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

type graphFixture struct {
	mu        sync.Mutex
	server    *httptest.Server
	requests  []recordedRequest
	calFail   bool
	eventFail bool
	fail      string // requests whose path contains this get an error
}

type recordedRequest struct {
	Method string
	Path   string
	Query  string
	Body   []byte
}

func newGraphFixture(t *testing.T) *graphFixture {
	t.Helper()
	f := &graphFixture{}
	f.server = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.server.Close)
	t.Setenv("OUTLOOKGO_GRAPH_BASE", f.server.URL+"/v1.0")
	return f
}

func (f *graphFixture) last() recordedRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.requests) == 0 {
		return recordedRequest{}
	}
	return f.requests[len(f.requests)-1]
}

func (f *graphFixture) setCalFail(v bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calFail = v
}

func (f *graphFixture) setFail(part string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail = part
}

// sent returns the recorded requests other than GET.
func (f *graphFixture) sent() []recordedRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []recordedRequest
	for _, r := range f.requests {
		if r.Method != http.MethodGet {
			out = append(out, r)
		}
	}
	return out
}

func (f *graphFixture) handle(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.requests = append(f.requests, recordedRequest{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Body: body})
	calFail, fail := f.calFail, f.fail
	f.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	path := strings.TrimPrefix(r.URL.Path, "/v1.0")
	if calFail && (path == "/me/calendarView" || path == "/me/events") {
		w.WriteHeader(http.StatusBadGateway)
		io.WriteString(w, `{"error":{"code":"ErrorTimeout","message":"simulated outage"}}`)
		return
	}

	if fail != "" && strings.Contains(path, fail) {
		w.WriteHeader(http.StatusNotFound)
		io.WriteString(w, `{"error":{"code":"ErrorItemNotFound","message":"simulated failure"}}`)
		return
	}

	switch {
	case path == "/me/messages" && r.Method == http.MethodPost, strings.Contains(path, "/createReply"), strings.HasSuffix(path, "/createForward"):
		io.WriteString(w, `{"id":"draft1","subject":"RE: Quarterly report","body":{"contentType":"html","content":"<html><body><p>quoted</p></body></html>"}}`)
	case strings.HasSuffix(path, "/createUploadSession"):
		io.WriteString(w, `{"uploadUrl":"http://`+r.Host+`/v1.0/upload"}`)
	case strings.HasSuffix(path, "/send"):
		w.WriteHeader(http.StatusAccepted)
	case path == "/me":
		io.WriteString(w, `{"id":"u1","displayName":"Alice","mail":"alice@example.com"}`)
	case path == "/me/mailFolders":
		io.WriteString(w, `{"value":[
			{"id":"inbox","displayName":"Inbox","unreadItemCount":2,"totalItemCount":10},
			{"id":"archive","displayName":"Archive","unreadItemCount":0,"totalItemCount":5}]}`)
	case strings.HasSuffix(path, "/messages") && strings.Contains(path, "mailFolders"):
		// Second page (cursor follow-up) — one more message, no further pages.
		if strings.Contains(r.URL.RawQuery, "skiptoken=") {
			io.WriteString(w, `{"value":[`+fixtureMessage2()+`]}`)
			return
		}
		page := `{"value":[` + fixtureMessage() + `],
			"@odata.nextLink":"http://` + r.Host + `/v1.0/me/mailFolders/inbox/messages?$skiptoken=page2"}`
		io.WriteString(w, page)
	case path == "/me/messages":
		io.WriteString(w, `{"value":[`+fixtureMessage()+`]}`)
	case strings.HasSuffix(path, "/sendMail"):
		w.WriteHeader(http.StatusAccepted)
	case strings.HasSuffix(path, "/reply") || strings.HasSuffix(path, "/replyAll") || strings.HasSuffix(path, "/forward"):
		w.WriteHeader(http.StatusAccepted)
	case strings.HasSuffix(path, "/move"):
		io.WriteString(w, fixtureMessage())
	case strings.HasSuffix(path, "/attachments"):
		io.WriteString(w, `{"value":[{"id":"att1","name":"report.txt","contentType":"text/plain","size":5}]}`)
	case strings.Contains(path, "/attachments/") && strings.HasSuffix(path, "/$value"):
		io.WriteString(w, "hello")
	case strings.HasSuffix(path, "/me/calendarView") || path == "/me/calendarView":
		io.WriteString(w, `{"value":[`+fixtureEvent()+`]}`)
	case path == "/me/events" && r.Method == http.MethodPost:
		io.WriteString(w, fixtureEvent())
	case strings.HasPrefix(path, "/me/events/") && r.Method == http.MethodPatch:
		io.WriteString(w, fixtureEvent())
	case strings.HasPrefix(path, "/me/events/") && r.Method == http.MethodDelete:
		w.WriteHeader(http.StatusNoContent)
	case strings.HasPrefix(path, "/me/events/") && r.Method == http.MethodPost:
		w.WriteHeader(http.StatusAccepted)
	case strings.HasPrefix(path, "/me/events/"):
		io.WriteString(w, fixtureEvent())
	case strings.HasPrefix(path, "/me/messages/"):
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		io.WriteString(w, fixtureMessageDetail())
	default:
		io.WriteString(w, `{}`)
	}
}

func fixtureMessage() string {
	return `{"id":"msg1","subject":"Quarterly report","bodyPreview":"Numbers attached",
		"from":{"emailAddress":{"name":"Bob","address":"bob@example.com"}},
		"receivedDateTime":"2026-01-02T03:04:05Z","isRead":false,"hasAttachments":true}`
}

func fixtureMessage2() string {
	return `{"id":"msg2","subject":"Second page message","bodyPreview":"More mail",
		"from":{"emailAddress":{"name":"Carol","address":"carol@example.com"}},
		"receivedDateTime":"2026-01-01T03:04:05Z","isRead":true,"hasAttachments":false}`
}

func fixtureMessageDetail() string {
	return `{"id":"msg1","subject":"Quarterly report","webLink":"https://outlook.example/x",
		"from":{"emailAddress":{"name":"Bob","address":"bob@example.com"}},
		"toRecipients":[{"emailAddress":{"address":"alice@example.com"}}],
		"receivedDateTime":"2026-01-02T03:04:05Z","isRead":false,"hasAttachments":true,
		"body":{"contentType":"html","content":"<p>Hello <b>Alice</b></p>"}}`
}

func fixtureEvent() string {
	return `{"id":"ev1","subject":"Standup",
		"start":{"dateTime":"2026-02-01T09:00:00.0000000","timeZone":"UTC"},
		"end":{"dateTime":"2026-02-01T09:30:00.0000000","timeZone":"UTC"},
		"location":{"displayName":"Room 1"},
		"organizer":{"emailAddress":{"name":"Alice","address":"alice@example.com"}},
		"attendees":[{"emailAddress":{"address":"bob@example.com"},"type":"required","status":{"response":"accepted"}}],
		"responseStatus":{"response":"organizer"},
		"bodyPreview":"sync","webLink":"https://outlook.example/ev1"}`
}
