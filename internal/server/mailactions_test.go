package server

import (
	"net/http"
	"strings"
	"testing"
)

func TestMailActionsGraph(t *testing.T) {
	testConfigDir(t)
	fx := newGraphFixture(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)

	cases := []struct {
		action     string
		dest       string
		wantMethod string
		wantPath   string
	}{
		{"read", "", "PATCH", "/v1.0/me/messages/msg1"},
		{"unread", "", "PATCH", "/v1.0/me/messages/msg1"},
		{"move", "archive", "POST", "/v1.0/me/messages/msg1/move"},
		{"archive", "", "POST", "/v1.0/me/messages/msg1/move"},
		{"junk", "", "POST", "/v1.0/me/messages/msg1/move"},
		{"delete", "", "POST", "/v1.0/me/messages/msg1/move"},
		{"delete", "permanent", "DELETE", "/v1.0/me/messages/msg1"},
	}
	for _, tc := range cases {
		code, body := doJSON(t, testHandler(s), "POST", "/api/mail/action", map[string]any{
			"account": acct.Email, "folder": "inbox", "ids": []string{"msg1"}, "action": tc.action, "dest": tc.dest,
		})
		if code != 200 {
			t.Fatalf("%s: code=%d body=%v", tc.action, code, body)
		}
		last := fx.last()
		if last.Method != tc.wantMethod || last.Path != tc.wantPath {
			t.Errorf("%s: request = %s %s, want %s %s", tc.action, last.Method, last.Path, tc.wantMethod, tc.wantPath)
		}
	}

	code, _ := doJSON(t, testHandler(s), "POST", "/api/mail/action", map[string]any{
		"account": acct.Email, "ids": []string{"msg1"}, "action": "bogus",
	})
	if code != http.StatusBadGateway {
		t.Errorf("bogus action code = %d", code)
	}
}

func TestSendReplyForwardGraph(t *testing.T) {
	testConfigDir(t)
	fx := newGraphFixture(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)

	code, body := doJSON(t, testHandler(s), "POST", "/api/mail/send", map[string]any{
		"account": acct.Email, "to": []string{"bob@example.com"}, "subject": "Hi", "body": "Hello",
	})
	if code != 200 {
		t.Fatalf("send code=%d body=%v", code, body)
	}
	last := fx.last()
	if last.Path != "/v1.0/me/sendMail" || !strings.Contains(string(last.Body), `"subject":"Hi"`) {
		t.Errorf("send request = %s %s", last.Path, last.Body)
	}

	if code, _ := doJSON(t, testHandler(s), "POST", "/api/mail/reply", map[string]any{
		"account": acct.Email, "id": "msg1", "all": true, "body": "thanks",
	}); code != 200 || fx.last().Path != "/v1.0/me/messages/msg1/replyAll" {
		t.Errorf("reply = %d %s", code, fx.last().Path)
	}

	if code, _ := doJSON(t, testHandler(s), "POST", "/api/mail/forward", map[string]any{
		"account": acct.Email, "id": "msg1", "to": []string{"carol@example.com"}, "body": "fyi",
	}); code != 200 || fx.last().Path != "/v1.0/me/messages/msg1/forward" {
		t.Errorf("forward = %d %s", code, fx.last().Path)
	}

	if code, _ := doJSON(t, testHandler(s), "POST", "/api/mail/send", map[string]any{
		"account": acct.Email, "to": []string{}, "subject": "x",
	}); code != http.StatusBadRequest {
		t.Errorf("empty recipients code = %d", code)
	}
}

func TestAttachmentDownloadGraph(t *testing.T) {
	testConfigDir(t)
	newGraphFixture(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)

	code, body := doJSON(t, testHandler(s), "GET", "/api/mail/attachments?account="+acct.Email+"&id=msg1", nil)
	if code != 200 || len(body["attachments"].([]any)) != 1 {
		t.Fatalf("attachments code=%d body=%v", code, body)
	}

	rec := doRaw(t, testHandler(s), "GET", "/api/mail/attachment?account="+acct.Email+"&id=msg1&attId=att1&name=report.txt")
	if rec.Code != 200 || rec.Body.String() != "hello" {
		t.Fatalf("download code=%d body=%q", rec.Code, rec.Body.String())
	}
	if disp := rec.Header().Get("Content-Disposition"); !strings.Contains(disp, "report.txt") {
		t.Errorf("disposition = %q", disp)
	}
}

func TestMailIMAPEndToEnd(t *testing.T) {
	testConfigDir(t)
	acct, _ := imapAccount(t)
	s := newTestServer(t, acct)
	h := testHandler(s)

	code, body := doJSON(t, h, "GET", "/api/mail/folders?account="+acct.Email, nil)
	if code != 200 {
		t.Fatalf("folders code=%d body=%v", code, body)
	}
	folders := body["folders"].([]any)
	names := map[string]bool{}
	for _, f := range folders {
		names[f.(map[string]any)["name"].(string)] = true
	}
	if !names["INBOX"] || !names["Archive"] || !names["Junk"] {
		t.Fatalf("folders = %v", names)
	}

	code, body = doJSON(t, h, "GET", "/api/mail/messages?account="+acct.Email, nil)
	if code != 200 {
		t.Fatalf("messages code=%d", code)
	}
	msgs := body["messages"].([]any)
	if len(msgs) != 1 {
		t.Fatalf("messages = %v", msgs)
	}
	m := msgs[0].(map[string]any)
	if m["subject"] != "IMAP API test" || m["id"] != "1" {
		t.Fatalf("message = %v", m)
	}

	code, body = doJSON(t, h, "GET", "/api/mail/message?account="+acct.Email+"&id=1", nil)
	if code != 200 || !strings.Contains(body["text"].(string), "hello from imap") {
		t.Fatalf("detail code=%d body=%v", code, body)
	}
	atts := body["attachments"].([]any)
	if len(atts) != 1 || atts[0].(map[string]any)["id"] != "0" {
		t.Fatalf("attachments = %v", atts)
	}

	rec := doRaw(t, h, "GET", "/api/mail/attachment?account="+acct.Email+"&id=1&attId=0")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "file body") {
		t.Fatalf("attachment download code=%d body=%q", rec.Code, rec.Body.String())
	}

	// Mark read then archive.
	if code, _ := doJSON(t, h, "POST", "/api/mail/action", map[string]any{
		"account": acct.Email, "folder": "INBOX", "ids": []string{"1"}, "action": "read",
	}); code != 200 {
		t.Fatalf("mark read code=%d", code)
	}
	if code, body := doJSON(t, h, "POST", "/api/mail/action", map[string]any{
		"account": acct.Email, "folder": "INBOX", "ids": []string{"1"}, "action": "archive",
	}); code != 200 {
		t.Fatalf("archive code=%d body=%v", code, body)
	}
	_, body = doJSON(t, h, "GET", "/api/mail/messages?account="+acct.Email+"&folder=Archive", nil)
	if len(body["messages"].([]any)) != 1 {
		t.Fatalf("archive list = %v", body["messages"])
	}
}

func TestMailIMAPReplyAndSend(t *testing.T) {
	testConfigDir(t)
	acct, smtp := imapAccount(t)
	s := newTestServer(t, acct)
	h := testHandler(s)

	if code, body := doJSON(t, h, "POST", "/api/mail/reply", map[string]any{
		"account": acct.Email, "folder": "INBOX", "id": "1", "body": "thanks!",
	}); code != 200 {
		t.Fatalf("reply code=%d body=%v", code, body)
	}
	sub := smtp.Wait(t)
	if sub.From != acct.Email || len(sub.Rcpt) != 1 || sub.Rcpt[0] != "carol@example.com" {
		t.Fatalf("reply submission = %+v", sub)
	}
	if !strings.Contains(string(sub.Data), "thanks!") || !strings.Contains(string(sub.Data), "Re: IMAP API test") {
		t.Errorf("reply data = %q", sub.Data)
	}

	if code, body := doJSON(t, h, "POST", "/api/mail/send", map[string]any{
		"account": acct.Email, "to": []string{"dave@example.com"}, "subject": "Direct", "body": "hi",
	}); code != 200 {
		t.Fatalf("send code=%d body=%v", code, body)
	}
	sub = smtp.Wait(t)
	if len(sub.Rcpt) != 1 || sub.Rcpt[0] != "dave@example.com" || !strings.Contains(string(sub.Data), "Subject: Direct") {
		t.Fatalf("send submission = %+v", sub)
	}
}
