package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// graphMock is a configurable Microsoft Graph stub.
type graphMock struct {
	mu         sync.Mutex
	server     *httptest.Server
	lastMethod string
	lastPath   string
	lastQuery  string
	lastBody   []byte
}

func newGraphMock(t *testing.T) *graphMock {
	t.Helper()
	m := &graphMock{}
	m.server = httptest.NewServer(http.HandlerFunc(m.handle))
	t.Cleanup(m.server.Close)
	t.Setenv("OUTLOOKGO_GRAPH_BASE", m.server.URL+"/v1.0")
	return m
}
func (m *graphMock) handle(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	m.mu.Lock()
	m.lastMethod = r.Method
	m.lastPath = r.URL.Path
	m.lastQuery = r.URL.RawQuery
	m.lastBody = body
	m.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	path := strings.TrimPrefix(r.URL.Path, "/v1.0")
	switch {
	case path == "/me":
		io.WriteString(w, `{"id":"u1","displayName":"Alice","mail":"alice@example.com","userPrincipalName":"alice@example.com"}`)
	case path == "/me/mailFolders":
		io.WriteString(w, `{"value":[
			{"id":"inbox","displayName":"Inbox","unreadItemCount":2,"totalItemCount":10},
			{"id":"archive","displayName":"Archive","unreadItemCount":0,"totalItemCount":5}]}`)
	case strings.HasPrefix(path, "/me/mailFolders/") && strings.HasSuffix(path, "/childFolders"):
		io.WriteString(w, `{"value":[]}`)
	case strings.HasSuffix(path, "/messages") && strings.Contains(path, "mailFolders"):
		io.WriteString(w, `{"value":[`+sampleMessageJSON()+`]}`)
	case path == "/me/messages" && r.URL.Query().Get("$search") != "":
		io.WriteString(w, `{"value":[`+sampleMessageJSON()+`]}`)
	case path == "/me/messages":
		io.WriteString(w, `{"value":[`+sampleMessageJSON()+`]}`)
	case strings.HasSuffix(path, "/sendMail"):
		w.WriteHeader(http.StatusAccepted)
	case strings.HasSuffix(path, "/reply") || strings.HasSuffix(path, "/replyAll") || strings.HasSuffix(path, "/forward"):
		w.WriteHeader(http.StatusAccepted)
	case strings.HasSuffix(path, "/move"):
		io.WriteString(w, sampleMessageJSON())
	case strings.HasSuffix(path, "/attachments"):
		io.WriteString(w, `{"value":[{"id":"att1","name":"report.txt","contentType":"text/plain","size":5}]}`)
	case strings.Contains(path, "/attachments/") && strings.HasSuffix(path, "/$value"):
		io.WriteString(w, "hello")
	case path == "/me/calendars":
		io.WriteString(w, `{"value":[{"id":"cal1","name":"Calendar","isDefaultCalendar":true,"canEdit":true}]}`)
	case path == "/me/calendarView":
		io.WriteString(w, `{"value":[`+sampleEventJSON()+`]}`)
	case path == "/me/events" && r.Method == http.MethodPost:
		io.WriteString(w, sampleEventJSON())
	case strings.HasPrefix(path, "/me/events/") && r.Method == http.MethodPatch:
		io.WriteString(w, sampleEventJSON())
	case strings.HasPrefix(path, "/me/events/") && r.Method == http.MethodDelete:
		w.WriteHeader(http.StatusNoContent)
	case strings.HasPrefix(path, "/me/events/") && r.Method == http.MethodPost:
		w.WriteHeader(http.StatusAccepted)
	case path == "/me/events/allday1":
		io.WriteString(w, `{"id":"allday1","isAllDay":true}`)
	case strings.HasPrefix(path, "/me/events/"):
		io.WriteString(w, sampleEventJSON())
	case strings.HasPrefix(path, "/me/messages/"):
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method == http.MethodPatch {
			w.WriteHeader(http.StatusOK)
			io.WriteString(w, sampleMessageJSON())
			return
		}
		io.WriteString(w, sampleMessageJSON())
	default:
		io.WriteString(w, `{}`)
	}
}
func sampleMessageJSON() string {
	return `{"id":"msg1","subject":"Quarterly report","bodyPreview":"preview",
		"from":{"emailAddress":{"name":"Bob","address":"bob@example.com"}},
		"toRecipients":[{"emailAddress":{"address":"alice@example.com"}}],
		"receivedDateTime":"2026-01-02T03:04:05Z","isRead":false,"hasAttachments":true,
		"body":{"contentType":"html","content":"<p>Hello <b>Alice</b></p>"},"webLink":"https://outlook.com/x"}`
}
func sampleEventJSON() string {
	return `{"id":"ev1","subject":"Standup",
		"start":{"dateTime":"2026-02-01T09:00:00.0000000","timeZone":"UTC"},
		"end":{"dateTime":"2026-02-01T09:30:00.0000000","timeZone":"UTC"},
		"location":{"displayName":"Room 1"},
		"organizer":{"emailAddress":{"name":"Alice","address":"alice@example.com"}},
		"attendees":[{"emailAddress":{"address":"bob@example.com"},"type":"required","status":{"response":"accepted"}}],
		"responseStatus":{"response":"organizer"},"bodyPreview":"sync"}`
}
func (m *graphMock) request() (method, path, query string, body []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lastMethod, m.lastPath, m.lastQuery, append([]byte(nil), m.lastBody...)
}
