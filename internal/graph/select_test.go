package graph

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRESTListsRequestOnlyNeededFields(t *testing.T) {
	var mu sync.Mutex
	queries := map[string]string{}
	c := restClient(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		queries[r.URL.Path] = r.URL.Query().Get("$select")
		mu.Unlock()
		io.WriteString(w, `{"value":[]}`)
	})
	ctx := context.Background()
	if _, err := c.ListMessages(ctx, ListOptions{Folder: "inbox", Top: 20}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SearchMessages(ctx, "x", 20); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListAttachments(ctx, "m1"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CalendarSummaries(ctx, time.Now(), time.Now().Add(time.Hour), 10); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"/me/mailFolders/inbox/messages": "BodyPreview",
		"/me/messages":                   "BodyPreview",
		"/me/messages/m1/attachments":    "ContentType",
		"/me/calendarView":               "OnlineMeetingUrl",
	} {
		fields := strings.Split(queries[path], ",")
		seen := map[string]bool{}
		for _, f := range fields {
			seen[f] = true
			if f == "" || f[:1] != strings.ToUpper(f[:1]) {
				t.Errorf("%s: field %q is not PascalCase", path, f)
			}
		}
		if !seen[want] {
			t.Errorf("%s: $select = %v, want %s", path, fields, want)
		}
		for _, heavy := range []string{"Body", "ContentBytes", "OnlineMeeting"} {
			if seen[heavy] {
				t.Errorf("%s: $select asks for %s", path, heavy)
			}
		}
	}
}

func TestRESTSelectFallsBackWhenRejected(t *testing.T) {
	var mu sync.Mutex
	with, without := 0, 0
	c := restClient(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Query().Has("$select") {
			with++
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, `{"error":{"code":"RequestBroker-ParseUri","message":"Could not find a property"}}`)
			return
		}
		without++
		io.WriteString(w, `{"value":[{"Id":"m1","Subject":"Hi"}]}`)
	})
	for i := 0; i < 3; i++ {
		msgs, err := c.ListMessages(context.Background(), ListOptions{Folder: "inbox"})
		if err != nil || len(msgs) != 1 {
			t.Fatalf("list %d = %v, %v", i, msgs, err)
		}
	}
	if with != 1 || without != 3 {
		t.Errorf("requests with/without $select = %d/%d, want 1/3", with, without)
	}
}

func TestSelectErrorsAreNotHidden(t *testing.T) {
	c := restClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		io.WriteString(w, `{"error":{"code":"ErrorAccessDenied","message":"no"}}`)
	})
	if _, err := c.ListMessages(context.Background(), ListOptions{}); err == nil || !strings.Contains(err.Error(), "ErrorAccessDenied") {
		t.Errorf("err = %v, want the server's reason", err)
	}
}

func TestCalendarSummariesOmitBodies(t *testing.T) {
	var sel string
	srv := newJSONServer(t, func(r *http.Request) string {
		sel = r.URL.Query().Get("$select")
		return `{"value":[{"id":"e1","onlineMeetingUrl":"https://join.example/1"}]}`
	})
	events, err := srv.CalendarSummaries(context.Background(), time.Now(), time.Now().Add(time.Hour), 10)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(","+sel+",", ",body,") || !strings.Contains(sel, "bodyPreview") {
		t.Errorf("$select = %q", sel)
	}
	if len(events) != 1 || events[0].OnlineMeetingURL != "https://join.example/1" {
		t.Errorf("events = %+v", events)
	}
}

func TestFoldersGetWellKnownNames(t *testing.T) {
	const localized = `{"value":[{"id":"1","displayName":"Posteingang"},{"id":"2","displayName":"Gelöschte Elemente"},{"id":"3","displayName":"Projekte"}]}`
	const english = `{"value":[{"id":"1","displayName":"Inbox"},{"id":"2","displayName":"Deleted Items"},{"id":"3","displayName":"Drafts"},
		{"id":"4","displayName":"Sent Items"},{"id":"5","displayName":"Junk Email"},{"id":"6","displayName":"Archive"},{"id":"7","displayName":"Projects"}]}`
	for _, tc := range []struct {
		name, folders string
		lookups       bool
	}{{"localized mailbox", localized, true}, {"english mailbox", english, false}} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			lookups := 0
			c := newRoutedServer(t, func(w http.ResponseWriter, r *http.Request) {
				// wellKnownName exists only in the beta API; v1.0 rejects it.
				if strings.Contains(r.URL.Query().Get("$select"), "wellKnownName") {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				switch r.URL.Path {
				case "/me/mailFolders":
					io.WriteString(w, tc.folders)
				case "/me/mailFolders/inbox":
					io.WriteString(w, `{"id":"1"}`)
				case "/me/mailFolders/deleteditems":
					io.WriteString(w, `{"id":"2"}`)
				default:
					w.WriteHeader(http.StatusNotFound)
				}
				if strings.Count(r.URL.Path, "/") == 3 {
					mu.Lock()
					lookups++
					mu.Unlock()
				}
			})
			for i := 0; i < 2; i++ {
				folders, err := c.ListFolders(context.Background())
				if err != nil {
					t.Fatal(err)
				}
				got := map[string]string{}
				for _, f := range folders {
					got[f.ID] = f.WellKnownName
				}
				if got["1"] != "inbox" || got["2"] != "deleteditems" {
					t.Errorf("well-known names = %v", got)
				}
				if folders[0].ID != "1" {
					t.Errorf("first folder = %+v, want the inbox", folders[0])
				}
			}
			if (lookups > 0) != tc.lookups || lookups > len(wellKnownFolders) {
				t.Errorf("lookups = %d", lookups)
			}
		})
	}
}

func newRoutedServer(t *testing.T, h http.HandlerFunc) *Client {
	c := restClient(t, h)
	c.REST = false
	return c
}

func newJSONServer(t *testing.T, reply func(*http.Request) string) *Client {
	return newRoutedServer(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, reply(r)) })
}
