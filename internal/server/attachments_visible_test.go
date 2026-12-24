package server

import (
	"fmt"
	"strings"
	"testing"
)

// The page hides attachments that are visible in the text. Everything else has
// to be listed, whatever the sender's mail program calls it.
func TestOnlyShownPicturesAreHiddenFromTheAttachments(t *testing.T) {
	acct, h, _ := mailbox(t, map[string]string{
		"/me/messages/m1": `{"id":"m1","hasAttachments":true,"body":{"contentType":"html","content":"<img src=\"cid:logo\"><img src=\"cid:photo\">"}}`,
		"/me/messages/m1/attachments": `{"value":[
			{"id":"a1","name":"logo.png","contentType":"image/png","size":4,"isInline":true},
			{"id":"a2","name":"photo.jpg","contentType":"image/jpeg","size":9000000,"isInline":true},
			{"id":"a3","name":"unused.png","contentType":"image/png","size":4,"isInline":true},
			{"id":"a4","name":"contract.pdf","contentType":"application/pdf","size":4,"isInline":true}]}`,
		"/me/messages/m1/attachments/a1": `{"id":"a1","contentType":"image/png","contentId":"logo","contentBytes":"AAAA"}`,
		"/me/messages/m1/attachments/a3": `{"id":"a3","contentType":"image/png","contentId":"other","contentBytes":"AAAA"}`,
	})
	_, body := doJSON(t, h, "GET", "/api/mail/message?id=m1&account="+acct.Email, nil)
	want := map[string]bool{"logo.png": true, "photo.jpg": false, "unused.png": false, "contract.pdf": false}
	for _, a := range body["attachments"].([]any) {
		a := a.(map[string]any)
		name := fmt.Sprint(a["name"])
		if hidden := a["inline"] == true; hidden != want[name] {
			t.Errorf("%s: inline = %v, want %v", name, hidden, want[name])
		}
	}
}

// Microsoft reports no attachments when a message only has embedded pictures.
func TestPicturesAreShownWithoutOtherAttachments(t *testing.T) {
	acct, h, seen := mailbox(t, map[string]string{
		"/me/messages/m1":                `{"id":"m1","hasAttachments":false,"body":{"contentType":"html","content":"<img src=\"cid:logo\">"}}`,
		"/me/messages/m2":                `{"id":"m2","hasAttachments":false,"body":{"contentType":"html","content":"<p>text</p>"}}`,
		"/me/messages/m1/attachments":    `{"value":[{"id":"a1","name":"logo.png","contentType":"image/png","size":4,"isInline":true}]}`,
		"/me/messages/m1/attachments/a1": `{"id":"a1","contentType":"image/png","contentId":"logo","contentBytes":"AAAA"}`,
	})
	_, body := doJSON(t, h, "GET", "/api/mail/message?id=m1&account="+acct.Email, nil)
	if html := fmt.Sprint(body["html"]); !strings.Contains(html, "data:image/png;base64,AAAA") {
		t.Errorf("html = %s, want the picture", html)
	}
	*seen = nil
	doJSON(t, h, "GET", "/api/mail/message?id=m2&account="+acct.Email, nil)
	if len(*seen) != 1 {
		t.Errorf("requests for a plain message: %q, want one", *seen)
	}
}

func TestCopyOnlyMessagesCanBeSent(t *testing.T) {
	acct, h, seen := mailbox(t, map[string]string{"/me/messages/m1/createForward": `{"id":"d1"}`})
	for _, tt := range []struct {
		name, path string
		fields     map[string]any
		want       int
	}{
		{"only Bcc", "/api/mail/send", map[string]any{"bcc": []string{"a@x.com"}}, 200},
		{"only Cc", "/api/mail/send", map[string]any{"cc": []string{"a@x.com"}}, 200},
		{"forward with only Bcc", "/api/mail/forward", map[string]any{"id": "m1", "to": []string{}, "bcc": []string{"a@x.com"}}, 200},
		{"nobody", "/api/mail/send", map[string]any{}, 400},
		{"forward to nobody", "/api/mail/forward", map[string]any{"id": "m1", "to": []string{}, "cc": []string{}}, 400},
		{"reply with all recipients removed", "/api/mail/reply", map[string]any{"id": "m1", "to": []string{}}, 400},
	} {
		tt.fields["account"], tt.fields["subject"], tt.fields["body"] = acct.Email, "s", "b"
		if code, body := doJSON(t, h, "POST", tt.path, tt.fields); code != tt.want {
			t.Errorf("%s: code = %d %v, want %d (requests %q)", tt.name, code, body, tt.want, *seen)
		}
	}
}
