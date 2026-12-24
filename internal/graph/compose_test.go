package graph

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
)

type sentCall struct {
	Method, Path string
	Body         map[string]any
	Range        string
	Auth         string
}

// draftServer behaves like the mailbox for the draft → edit → send sequence.
func draftServer(t *testing.T, fail string) (*Client, func() []sentCall) {
	t.Helper()
	var mu sync.Mutex
	var calls []sentCall
	c := newRoutedServer(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		call := sentCall{Method: r.Method, Path: r.URL.Path, Range: r.Header.Get("Content-Range"), Auth: r.Header.Get("Authorization")}
		_ = json.Unmarshal(raw, &call.Body)
		mu.Lock()
		calls = append(calls, call)
		mu.Unlock()
		if fail != "" && strings.HasSuffix(r.URL.Path, fail) {
			w.WriteHeader(http.StatusInternalServerError)
			io.WriteString(w, `{"error":{"code":"ErrorInternal","message":"simulated"}}`)
			return
		}
		switch {
		case strings.Contains(r.URL.Path, "/create") && !strings.HasSuffix(r.URL.Path, "createUploadSession"), r.URL.Path == "/me/messages":
			w.WriteHeader(http.StatusCreated)
			io.WriteString(w, `{"id":"draft1","subject":"RE: Hi","body":{"contentType":"html","content":"<html><head><style>p{}</style></head><body lang=\"de\"><hr>From: Bob<p>original</p></body></html>"}}`)
		case strings.HasSuffix(r.URL.Path, "createUploadSession"):
			fmt.Fprintf(w, `{"uploadUrl":"http://%s/upload/1"}`, r.Host)
		case strings.HasSuffix(r.URL.Path, "/send"):
			w.WriteHeader(http.StatusAccepted)
		case strings.HasPrefix(r.URL.Path, "/upload/"):
			w.WriteHeader(http.StatusOK)
		default:
			io.WriteString(w, `{}`)
		}
	})
	return c, func() []sentCall { mu.Lock(); defer mu.Unlock(); return append([]sentCall(nil), calls...) }
}

func callNames(calls []sentCall) string {
	names := make([]string, 0, len(calls))
	for _, c := range calls {
		names = append(names, c.Method+" "+c.Path)
	}
	return strings.Join(names, "\n")
}

func TestSendResponseKeepsEverythingEntered(t *testing.T) {
	for kind, create := range map[string]string{
		ResponseReply: "createReply", ResponseReplyAll: "createReplyAll", ResponseForward: "createForward",
	} {
		c, calls := draftServer(t, "")
		err := c.SendResponse(context.Background(), kind, "orig/1", DraftMessage{
			Subject:      "RE: Hi (edited)",
			Body:         &ItemBody{ContentType: "html", Content: "<p>My <b>answer</b></p>"},
			ToRecipients: []Recipient{{EmailAddress{Address: "new@example.com"}}},
			CcRecipients: []Recipient{},
			Attachments:  []Attachment{FileAttachment("a.txt", "text/plain", []byte("hi"))},
		})
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		got := calls()
		want := "POST /me/messages/orig/1/" + create + "\nPATCH /me/messages/draft1\nPOST /me/messages/draft1/attachments\nPOST /me/messages/draft1/send"
		if callNames(got) != want {
			t.Fatalf("%s calls:\n%s\nwant:\n%s", kind, callNames(got), want)
		}
		patch := got[1].Body
		if patch["subject"] != "RE: Hi (edited)" {
			t.Errorf("%s: subject = %v", kind, patch["subject"])
		}
		if text := fmt.Sprint(patch["toRecipients"]); !strings.Contains(text, "new@example.com") {
			t.Errorf("%s: to = %s", kind, text)
		}
		if cc, ok := patch["ccRecipients"].([]any); !ok || len(cc) != 0 {
			t.Errorf("%s: removed Cc recipients would come back: %v", kind, patch["ccRecipients"])
		}
		content := patch["body"].(map[string]any)["content"].(string)
		if !strings.Contains(content, `<body lang="de"><p>My <b>answer</b></p>`) || !strings.Contains(content, "<p>original</p>") {
			t.Errorf("%s: body = %s", kind, content)
		}
		if got[2].Body["name"] != "a.txt" {
			t.Errorf("%s: attachment = %v", kind, got[2].Body)
		}
	}
}

func TestSendResponseRemovesDraftOnFailure(t *testing.T) {
	c, calls := draftServer(t, "/attachments")
	err := c.SendResponse(context.Background(), ResponseReply, "m1", DraftMessage{
		Body: &ItemBody{ContentType: "text", Content: "a <b"}, Attachments: []Attachment{FileAttachment("a", "", []byte("x"))},
	})
	if err == nil || !strings.Contains(err.Error(), "simulated") {
		t.Fatalf("err = %v", err)
	}
	got := calls()
	if last := got[len(got)-1]; last.Method != http.MethodDelete || last.Path != "/me/messages/draft1" {
		t.Errorf("unfinished draft left in the mailbox:\n%s", callNames(got))
	}
	if strings.Contains(callNames(got), "/send") {
		t.Error("an incomplete message was sent")
	}
	if content := got[1].Body["body"].(map[string]any)["content"].(string); !strings.Contains(content, "a &lt;b") {
		t.Errorf("plain text is not escaped: %s", content)
	}
}

func TestLargeAttachmentsUseUploadSession(t *testing.T) {
	big := make([]byte, 7<<20)
	c, calls := draftServer(t, "")
	err := c.SendMessage(context.Background(), DraftMessage{
		Subject: "Big", ToRecipients: []Recipient{{EmailAddress{Address: "b@example.com"}}},
		Attachments: []Attachment{FileAttachment("small.txt", "text/plain", []byte("s")), FileAttachment("big.bin", "application/zip", big)},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	got := calls()
	names := callNames(got)
	if strings.Contains(names, "sendMail") || !strings.HasSuffix(names, "POST /me/messages/draft1/send") {
		t.Fatalf("calls:\n%s", names)
	}
	var ranges []string
	for _, call := range got {
		if strings.HasPrefix(call.Path, "/upload/") {
			ranges = append(ranges, call.Range)
			if call.Auth != "" {
				t.Error("the access token was sent to the upload address")
			}
		}
		if strings.HasSuffix(call.Path, "createUploadSession") {
			item, _ := call.Body["AttachmentItem"].(map[string]any)
			if item["name"] != "big.bin" || item["size"] != float64(len(big)) || item["attachmentType"] != "file" {
				t.Errorf("session = %v", call.Body)
			}
		}
	}
	if want := "[bytes 0-3276799/7340032 bytes 3276800-6553599/7340032 bytes 6553600-7340031/7340032]"; fmt.Sprint(ranges) != want {
		t.Errorf("ranges = %v, want %s", ranges, want)
	}

	// Small messages still go out in one request.
	c, calls = draftServer(t, "")
	if err := c.SendMessage(context.Background(), DraftMessage{Attachments: []Attachment{FileAttachment("s", "", []byte("s"))}}, true); err != nil {
		t.Fatal(err)
	}
	if names := callNames(calls()); names != "POST /me/sendMail" {
		t.Errorf("small message calls = %s", names)
	}
}
