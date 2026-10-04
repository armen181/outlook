package graph

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"outlookgo/internal/config"
)

func TestMeHappyPath(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/me" {
			t.Errorf("path = %s", r.URL.Path)
		}
		io.WriteString(w, `{"id":"1","displayName":"Alice","mail":"alice@example.com","userPrincipalName":"alice@example.com"}`)
	})
	u, err := c.Me(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if u.DisplayName != "Alice" || u.Mail != "alice@example.com" {
		t.Fatalf("user = %+v", u)
	}
}

func TestGetMessage(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/me/messages/msg-1" {
			t.Errorf("path = %s", r.URL.Path)
		}
		io.WriteString(w, `{"id":"msg-1","subject":"Hi","body":{"contentType":"html","content":"<p>hello</p>"},
			"toRecipients":[{"emailAddress":{"address":"b@c.com"}}],"hasAttachments":true}`)
	})
	m, err := c.GetMessage(context.Background(), "msg-1")
	if err != nil {
		t.Fatal(err)
	}
	if m.Subject != "Hi" || m.Body.ContentType != "html" || len(m.ToRecipients) != 1 {
		t.Fatalf("message = %+v", m)
	}
}

func TestMessageActions(t *testing.T) {
	type call struct {
		name   string
		invoke func(c *Client, h *recordingHandler) error
		method string
		path   string
		body   map[string]any
	}

	toRecipients := []any{map[string]any{"emailAddress": map[string]any{"address": "fwd@example.com"}}}

	tests := []call{
		{
			name: "reply",
			invoke: func(c *Client, h *recordingHandler) error {
				return c.Reply(context.Background(), "id1", "thanks", false)
			},
			method: http.MethodPost, path: "/me/messages/id1/reply",
			body: map[string]any{"comment": "thanks"},
		},
		{
			name: "replyAll",
			invoke: func(c *Client, h *recordingHandler) error {
				return c.Reply(context.Background(), "id1", "thanks all", true)
			},
			method: http.MethodPost, path: "/me/messages/id1/replyAll",
			body: map[string]any{"comment": "thanks all"},
		},
		{
			name: "forward",
			invoke: func(c *Client, h *recordingHandler) error {
				return c.Forward(context.Background(), "id2", "fyi", []string{"fwd@example.com"})
			},
			method: http.MethodPost, path: "/me/messages/id2/forward",
			body: map[string]any{"comment": "fyi", "toRecipients": toRecipients},
		},
		{
			name: "move",
			invoke: func(c *Client, h *recordingHandler) error {
				_, err := c.MoveMessage(context.Background(), "id3", "archive")
				return err
			},
			method: http.MethodPost, path: "/me/messages/id3/move",
			body: map[string]any{"destinationId": "archive"},
		},
		{
			name: "delete",
			invoke: func(c *Client, h *recordingHandler) error {
				return c.DeleteMessage(context.Background(), "id4")
			},
			method: http.MethodDelete, path: "/me/messages/id4",
		},
		{
			name: "setRead",
			invoke: func(c *Client, h *recordingHandler) error {
				return c.SetRead(context.Background(), "id5", true)
			},
			method: http.MethodPatch, path: "/me/messages/id5",
			body: map[string]any{"isRead": true},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := &recordingHandler{}
			c := testClient(t, h.handler)
			if err := tc.invoke(c, h); err != nil {
				t.Fatal(err)
			}
			if h.method != tc.method || h.path != tc.path {
				t.Errorf("request = %s %s", h.method, h.path)
			}
			if tc.body != nil {
				var got map[string]any
				if err := json.Unmarshal(h.rawBody, &got); err != nil {
					t.Fatalf("body decode: %v (%s)", err, h.rawBody)
				}
				if !jsonEqual(got, tc.body) {
					t.Errorf("body = %v, want %v", got, tc.body)
				}
			} else if len(h.rawBody) != 0 {
				t.Errorf("unexpected body %s", h.rawBody)
			}
		})
	}
}

type recordingHandler struct {
	method  string
	path    string
	rawBody []byte
}

func (h *recordingHandler) handler(w http.ResponseWriter, r *http.Request) {
	h.method = r.Method
	h.path = r.URL.Path
	h.rawBody, _ = io.ReadAll(r.Body)
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, `{}`)
}

func jsonEqual(a, b map[string]any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

func TestListAttachmentsAndDownload(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/me/messages/m1/attachments", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"value":[{"id":"a1","name":"f.txt","contentType":"text/plain","size":5}]}`)
	})
	mux.HandleFunc("/me/messages/m1/attachments/a1/$value", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "hello")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := NewClientWithHTTP(srv.Client())
	c.Base = srv.URL

	atts, err := c.ListAttachments(context.Background(), "m1")
	if err != nil {
		t.Fatal(err)
	}
	if len(atts) != 1 || atts[0].Name != "f.txt" {
		t.Fatalf("attachments = %+v", atts)
	}

	var buf strings.Builder
	if err := c.DownloadAttachment(context.Background(), "m1", "a1", &buf); err != nil {
		t.Fatal(err)
	}
	if buf.String() != "hello" {
		t.Fatalf("download = %q", buf.String())
	}
}

func TestFileAttachmentEncoding(t *testing.T) {
	att := FileAttachment("notes.txt", "text/plain", []byte("content"))
	if att.OdataType != "#microsoft.graph.fileAttachment" || att.Name != "notes.txt" {
		t.Errorf("attachment = %+v", att)
	}
	decoded, err := base64.StdEncoding.DecodeString(att.ContentBytes)
	if err != nil || string(decoded) != "content" {
		t.Errorf("content = %q err=%v", decoded, err)
	}
}

func TestListMessagesSearchWithinFolder(t *testing.T) {
	var query string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		io.WriteString(w, `{"value":[]}`)
	})
	if _, err := c.ListMessages(context.Background(), ListOptions{Folder: "archive", Search: "quarterly report", Top: 5}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(query, "%24search=%22quarterly+report%22") {
		t.Errorf("query = %q", query)
	}
	if strings.Contains(query, "%24orderby") {
		t.Errorf("search must not combine with orderby: %q", query)
	}
}

func TestListMessagesClampsTop(t *testing.T) {
	var query string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		io.WriteString(w, `{"value":[]}`)
	})
	if _, err := c.ListMessages(context.Background(), ListOptions{Top: -5}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(query, "%24top=25") {
		t.Errorf("query = %q", query)
	}
}

func TestAPIErrorFormatting(t *testing.T) {
	withCode := &APIError{Status: 400, Code: "ErrorInvalidRequest", Message: "bad"}
	if !strings.Contains(withCode.Error(), "ErrorInvalidRequest") || !strings.Contains(withCode.Error(), "400") {
		t.Errorf("error = %q", withCode.Error())
	}
	withoutCode := &APIError{Status: 500, Message: "boom"}
	if !strings.Contains(withoutCode.Error(), "500") || !strings.Contains(withoutCode.Error(), "boom") {
		t.Errorf("error = %q", withoutCode.Error())
	}
}

func TestAPIErrorPlainBody(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		io.WriteString(w, "upstream failure")
	})
	_, err := c.Me(context.Background())
	if err == nil || !strings.Contains(err.Error(), "upstream failure") {
		t.Fatalf("err = %v", err)
	}
}

func TestNoContentResponse(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	if err := c.DeleteMessage(context.Background(), "x"); err != nil {
		t.Fatal(err)
	}
}

func TestNewClientEnvBase(t *testing.T) {
	t.Setenv("OUTLOOKGO_GRAPH_BASE", "https://graph.microsoft.us/")
	c := NewClient(config.Account{Email: "a@b.com"})
	if c.Base != "https://graph.microsoft.us" {
		t.Errorf("base = %q", c.Base)
	}
}
