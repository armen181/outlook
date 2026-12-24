package graph

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func testClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	c := NewClientWithHTTP(srv.Client())
	c.Base = srv.URL
	return c
}

func TestListMessagesQuery(t *testing.T) {
	var gotPath, gotQuery string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"value":[{"id":"m1","subject":"Hello","isRead":false,"hasAttachments":true,
			"from":{"emailAddress":{"name":"Alice","address":"alice@example.com"}},
			"receivedDateTime":"2026-01-02T03:04:05Z"}]}`)
	})

	msgs, err := c.ListMessages(context.Background(), ListOptions{Folder: "inbox", Top: 5, UnreadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/me/mailFolders/inbox/messages" {
		t.Errorf("path = %q", gotPath)
	}
	for _, want := range []string{"%24top=5", "%24filter=isRead+eq+false", "%24orderby=receivedDateTime+desc"} {
		if !strings.Contains(gotQuery, want) {
			t.Errorf("query %q missing %q", gotQuery, want)
		}
	}
	if len(msgs) != 1 || msgs[0].Subject != "Hello" || msgs[0].From.EmailAddress.Address != "alice@example.com" {
		t.Fatalf("messages = %+v", msgs)
	}
}

func TestSearchMessagesQuery(t *testing.T) {
	var gotQuery string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		io.WriteString(w, `{"value":[]}`)
	})
	if _, err := c.SearchMessages(context.Background(), "from:alice invoice", 10); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(gotQuery, "%24search=%22from%3Aalice+invoice%22") {
		t.Errorf("search query = %q", gotQuery)
	}
}

func TestSendMessagePayload(t *testing.T) {
	var body map[string]any
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/me/sendMail" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		data, _ := io.ReadAll(r.Body)
		json.Unmarshal(data, &body)
		w.WriteHeader(http.StatusAccepted)
	})

	msg := DraftMessage{
		Subject:      "Test",
		Body:         &ItemBody{ContentType: "text", Content: "hi"},
		ToRecipients: []Recipient{{EmailAddress: EmailAddress{Address: "a@b.com"}}},
		Attachments:  []Attachment{FileAttachment("f.txt", "text/plain", []byte("data"))},
	}
	if err := c.SendMessage(context.Background(), msg, true); err != nil {
		t.Fatal(err)
	}
	m := body["message"].(map[string]any)
	if m["subject"] != "Test" {
		t.Errorf("subject = %v", m["subject"])
	}
	atts := m["attachments"].([]any)
	att := atts[0].(map[string]any)
	if att["@odata.type"] != "#microsoft.graph.fileAttachment" || att["name"] != "f.txt" {
		t.Errorf("attachment = %v", att)
	}
	if body["saveToSentItems"] != true {
		t.Errorf("saveToSentItems = %v", body["saveToSentItems"])
	}
}

func TestAPIError(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":{"code":"InvalidAuthenticationToken","message":"Access token has expired."}}`)
	})
	_, err := c.Me(context.Background())
	if err == nil {
		t.Fatal("expected error")
	}
	apiErr, ok := err.(*APIError)
	if !ok {
		t.Fatalf("error type = %T", err)
	}
	if apiErr.Status != 401 || apiErr.Code != "InvalidAuthenticationToken" {
		t.Errorf("api error = %+v", apiErr)
	}
}

func TestListFoldersFollowsPagination(t *testing.T) {
	var page atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch page.Add(1) {
		case 1:
			json.NewEncoder(w).Encode(map[string]any{
				"value": []Folder{{ID: "f1", DisplayName: "Inbox", ChildFolderCount: 1}},
			})
		default:
			json.NewEncoder(w).Encode(map[string]any{"value": []Folder{
				{ID: "f2", DisplayName: "Child", ParentFolderID: "f1"},
			}})
		}
	})

	folders, err := c.ListFolders(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(folders) != 2 {
		t.Fatalf("folders = %+v", folders)
	}
}
