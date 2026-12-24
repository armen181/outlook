package server

import (
	"encoding/base64"
	"fmt"
	"outlookgo/internal/imapmail"
	"strings"
	"testing"
)

func upload(name string, data []byte) map[string]any {
	return map[string]any{"name": name, "contentType": "text/plain", "dataBase64": base64.StdEncoding.EncodeToString(data)}
}

func TestIMAPSendCarriesAttachmentsAndHidesBcc(t *testing.T) {
	testConfigDir(t)
	acct, smtp := imapAccount(t)
	h := testHandler(newTestServer(t, acct))
	code, body := doJSON(t, h, "POST", "/api/mail/send", map[string]any{
		"account": acct.Email, "to": []string{"b@example.com"}, "bcc": []string{"secret@example.com"}, "subject": "x",
		"body": "<p>x</p>", "html": true, "attachments": []map[string]any{upload("plan.txt", []byte("the plan"))},
	})
	if code != 200 {
		t.Fatalf("send: %d %v", code, body)
	}
	sub := smtp.Wait(t)
	msg, err := imapmail.ParseMessage(sub.Data)
	if err != nil {
		t.Fatal(err)
	}
	if len(msg.Attachments) != 1 || msg.Attachments[0].Filename != "plan.txt" || strings.TrimSpace(string(msg.Attachments[0].Data)) != "the plan" {
		t.Errorf("attachments = %+v", msg.Attachments)
	}
	if strings.Contains(string(sub.Data), "secret@example.com") {
		t.Error("the Bcc recipient is visible to everyone")
	}
	if len(sub.Rcpt) != 2 {
		t.Errorf("delivered to %v", sub.Rcpt)
	}
}

func TestSendAttachmentLimits(t *testing.T) {
	testConfigDir(t)
	acct := graphAccount()
	seedToken(t, acct)
	h := testHandler(newTestServer(t, acct))
	fx := newGraphFixture(t)
	send := func(files ...map[string]any) (int, string) {
		code, body := doJSON(t, h, "POST", "/api/mail/send", map[string]any{"account": acct.Email, "to": []string{"b@example.com"}, "attachments": files})
		return code, fmt.Sprint(body["error"])
	}
	if code, msg := send(upload("five.bin", make([]byte, 5<<20))); code != 200 {
		t.Errorf("5 MB attachment: %d %s", code, msg)
	}
	if last := fx.last(); !strings.HasSuffix(last.Path, "/draft1/send") {
		t.Errorf("last request = %s", last.Path)
	}
	// The limit applies to the message, not to each file.
	if code, msg := send(upload("a", make([]byte, 13<<20)), upload("b", make([]byte, 13<<20))); code != 400 || !strings.Contains(msg, "25 MB") {
		t.Errorf("26 MB in two files: %d %s", code, msg)
	}
	if code, msg := send(upload("huge", make([]byte, 40<<20))); code != 413 || !strings.Contains(msg, "too large") {
		t.Errorf("40 MB: %d %s", code, msg)
	}
}

func TestResponsesKeepEditedFields(t *testing.T) {
	testConfigDir(t)
	acct := graphAccount()
	seedToken(t, acct)
	h := testHandler(newTestServer(t, acct))
	fx := newGraphFixture(t)
	for _, tc := range []struct {
		path string
		all  bool
		want string
	}{
		{"/api/mail/reply", false, "/createReply"},
		{"/api/mail/reply", true, "/createReplyAll"},
		{"/api/mail/forward", false, "/createForward"},
	} {
		fx.mu.Lock()
		fx.requests = nil
		fx.mu.Unlock()
		code, body := doJSON(t, h, "POST", tc.path, map[string]any{
			"account": acct.Email, "id": "msg1", "all": tc.all, "html": true, "body": "<b>Hi</b>", "subject": "Changed",
			"to": []string{"New Person <new@example.com>"}, "cc": []string{}, "bcc": []string{"b@example.com"},
			"attachments": []map[string]any{upload("a.txt", []byte("hi"))},
		})
		if code != 200 {
			t.Fatalf("%s: %d %v", tc.want, code, body)
		}
		sent := fx.sent()
		if len(sent) != 4 || !strings.HasSuffix(sent[0].Path, tc.want) || !strings.HasSuffix(sent[3].Path, "/draft1/send") {
			t.Fatalf("%s requests = %+v", tc.want, sent)
		}
		patch := string(sent[1].Body)
		for _, want := range []string{`"subject":"Changed"`, `"address":"new@example.com"`, `"name":"New Person"`, `"ccRecipients":[]`, `"b@example.com"`, "quoted"} {
			if !strings.Contains(patch, want) {
				t.Errorf("%s: %s missing in %s", tc.want, want, patch)
			}
		}
		if !strings.Contains(string(sent[2].Body), `"a.txt"`) {
			t.Errorf("%s: attachment request = %s", tc.want, sent[2].Body)
		}
	}
}

func TestIMAPReplyKeepsEditedFields(t *testing.T) {
	testConfigDir(t)
	acct, smtp := imapAccount(t)
	h := testHandler(newTestServer(t, acct))
	code, body := doJSON(t, h, "POST", "/api/mail/reply", map[string]any{
		"account": acct.Email, "folder": "inbox", "id": "1", "html": true, "body": "<b>Hi</b>", "subject": "Changed",
		"to": []string{"new@example.com"}, "attachments": []map[string]any{upload("a.txt", []byte("hi"))},
	})
	if code != 200 {
		t.Fatalf("reply: %d %v", code, body)
	}
	msg, err := imapmail.ParseMessage(smtp.Wait(t).Data)
	if err != nil {
		t.Fatal(err)
	}
	if msg.To != "new@example.com" || msg.Subject != "Changed" || len(msg.Attachments) != 1 || !strings.Contains(msg.HTML, "<b>Hi</b>") || !strings.Contains(msg.HTML, "hello from imap") {
		t.Errorf("reply = %+v", msg)
	}
}
