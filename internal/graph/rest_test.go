package graph

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"outlookgo/internal/auth"
	"outlookgo/internal/config"
)

// restClient builds a client in legacy Outlook REST mode against a test server.
func restClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	c := NewClientWithHTTP(srv.Client())
	c.Base = srv.URL
	c.REST = true
	return c
}

func TestResourceSelection(t *testing.T) {
	outlook := config.Account{Email: "a@corp.com", Protocol: config.ProtocolGraph, ClientID: "outlook"}
	if got := auth.ResourceFor(outlook); got != auth.ResourceOutlook {
		t.Errorf("outlook preset resource = %q", got)
	}
	scopes := auth.ScopesFor(outlook)
	joined := strings.Join(scopes, " ")
	if !strings.Contains(joined, "https://outlook.office365.com/Mail.ReadWrite") {
		t.Errorf("outlook scopes = %v", scopes)
	}
	if strings.Contains(joined, "graph.microsoft.com") {
		t.Errorf("outlook scopes must not target Graph: %v", scopes)
	}

	office := config.Account{ClientID: "office"}
	if got := auth.ResourceFor(office); got != auth.ResourceOutlook {
		t.Errorf("office preset resource = %q", got)
	}

	graphCLI := config.Account{ClientID: "graph"}
	if got := auth.ResourceFor(graphCLI); got != auth.ResourceGraph {
		t.Errorf("graph preset resource = %q", got)
	}
	if scopes := auth.ScopesFor(graphCLI); !strings.Contains(strings.Join(scopes, " "), "graph.microsoft.com") {
		t.Errorf("graph scopes = %v", scopes)
	}

	// An explicit account override always wins.
	override := config.Account{ClientID: "outlook", Resource: "graph"}
	if got := auth.ResourceFor(override); got != auth.ResourceGraph {
		t.Errorf("explicit resource = %q", got)
	}
}

func TestNewClientForSelectsEndpoint(t *testing.T) {
	t.Setenv("OUTLOOKGO_GRAPH_BASE", "")
	rest := NewClientFor(config.Account{Email: "a@corp.com", ClientID: "outlook"})
	if !rest.REST || rest.Base != "https://outlook.office365.com/api/v2.0" {
		t.Errorf("outlook client = %+v", rest.Base)
	}
	g := NewClientFor(config.Account{Email: "a@corp.com", ClientID: "graph"})
	if g.REST || g.Base != BaseURL {
		t.Errorf("graph client = %q rest=%v", g.Base, g.REST)
	}
	gov := NewClientFor(config.Account{Email: "a@gov.com", ClientID: "outlook", Cloud: "gov"})
	if gov.Base != "https://outlook.office365.us/api/v2.0" {
		t.Errorf("gov client = %q", gov.Base)
	}
}

func TestRESTSendMailShape(t *testing.T) {
	var gotPath string
	var body map[string]any
	c := restClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		json.NewDecoder(r.Body).Decode(&body)
		w.WriteHeader(http.StatusAccepted)
	})

	err := c.SendMessage(context.Background(), DraftMessage{
		Subject:      "Hi",
		Body:         &ItemBody{ContentType: "Text", Content: "hello"},
		ToRecipients: []Recipient{{EmailAddress: EmailAddress{Address: "bob@corp.com"}}},
		Attachments:  []Attachment{{OdataType: graphAttachmentType, Name: "f.txt", ContentBytes: "aGk="}},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/me/sendmail" {
		t.Errorf("path = %q", gotPath)
	}
	msg, ok := body["Message"].(map[string]any)
	if !ok {
		t.Fatalf("body = %v", body)
	}
	if body["SaveToSentItems"] != true {
		t.Errorf("SaveToSentItems = %v", body["SaveToSentItems"])
	}
	if msg["Subject"] != "Hi" {
		t.Errorf("Subject = %v", msg["Subject"])
	}
	tos := msg["ToRecipients"].([]any)
	addr := tos[0].(map[string]any)["EmailAddress"].(map[string]any)["Address"]
	if addr != "bob@corp.com" {
		t.Errorf("recipient = %v", tos)
	}
	att := msg["Attachments"].([]any)[0].(map[string]any)
	if att["@odata.type"] != restAttachmentType {
		t.Errorf("attachment type = %v", att["@odata.type"])
	}
}

func TestRESTWriteShapes(t *testing.T) {
	var calls []string
	var bodies []map[string]any
	c := restClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		var b map[string]any
		json.NewDecoder(r.Body).Decode(&b)
		bodies = append(bodies, b)
		io.WriteString(w, `{"id":"m1"}`)
	})

	ctx := context.Background()
	if _, err := c.MoveMessage(ctx, "m1", "archive"); err != nil {
		t.Fatal(err)
	}
	if err := c.SetRead(ctx, "m1", true); err != nil {
		t.Fatal(err)
	}
	if err := c.Reply(ctx, "m1", "thanks", true); err != nil {
		t.Fatal(err)
	}

	if calls[0] != "POST /me/messages/m1/move" || bodies[0]["DestinationId"] != "archive" {
		t.Errorf("move = %s %v", calls[0], bodies[0])
	}
	if bodies[1]["IsRead"] != true {
		t.Errorf("read = %v", bodies[1])
	}
	if calls[2] != "POST /me/messages/m1/replyall" || bodies[2]["Comment"] != "thanks" {
		t.Errorf("reply = %s %v", calls[2], bodies[2])
	}
}

func TestRESTCalendarAndMeShapes(t *testing.T) {
	var paths []string
	var bodies []map[string]any
	c := restClient(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		var b map[string]any
		json.NewDecoder(r.Body).Decode(&b)
		bodies = append(bodies, b)
		switch r.URL.Path {
		case "/me":
			io.WriteString(w, `{"Id":"u1","DisplayName":"Aram","EmailAddress":"a@corp.com"}`)
		default:
			io.WriteString(w, `{"Id":"e1","Subject":"Sync"}`)
		}
	})

	me, err := c.Me(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if me.Mail != "a@corp.com" || me.DisplayName != "Aram" {
		t.Errorf("me = %+v", me)
	}

	_, err = c.CreateEvent(context.Background(), EventInput{
		Subject: "Sync",
		Start:   DateTimeTimeZone{DateTime: "2026-10-02T10:00:00", TimeZone: "UTC"},
		End:     DateTimeTimeZone{DateTime: "2026-10-02T11:00:00", TimeZone: "UTC"},
		Attendees: []Attendee{{
			EmailAddress: EmailAddress{Address: "bob@corp.com"}, Type: "required",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	body := bodies[1]
	if body["Subject"] != "Sync" {
		t.Errorf("event body = %v", body)
	}
	start := body["Start"].(map[string]any)
	if start["DateTime"] == nil || start["TimeZone"] != "UTC" {
		t.Errorf("start = %v", start)
	}
	att := body["Attendees"].([]any)[0].(map[string]any)
	if att["Type"] != "required" || att["EmailAddress"].(map[string]any)["Address"] != "bob@corp.com" {
		t.Errorf("attendee = %v", att)
	}

	if err := c.RespondEvent(context.Background(), "e1", ResponseAccept, "", true); err != nil {
		t.Fatal(err)
	}
	if bodies[2]["SendResponse"] != true {
		t.Errorf("respond = %v", bodies[2])
	}
}

func TestRESTListQueryShape(t *testing.T) {
	var query string
	c := restClient(t, func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		io.WriteString(w, `{"value":[{"Id":"m1","Subject":"Hello","ReceivedDateTime":"2026-01-02T03:04:05Z"}]}`)
	})
	msgs, err := c.ListMessages(context.Background(), ListOptions{Folder: "inbox", Top: 5, UnreadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(query, "%24orderby=ReceivedDateTime+desc") || !strings.Contains(query, "%24filter=IsRead+eq+false") {
		t.Errorf("query = %q", query)
	}
	if !strings.Contains(query, "%24select=Id%2CSubject") {
		t.Errorf("legacy API wants PascalCase names in $select: %q", query)
	}
	if len(msgs) != 1 || msgs[0].Subject != "Hello" {
		t.Errorf("parsed messages = %+v", msgs)
	}
}
