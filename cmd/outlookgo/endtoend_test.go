package main

import (
	"encoding/json"
	"net/http"
	"os"
	"outlookgo/internal/config"
	"path/filepath"
	"strings"
	"testing"
)

func TestGraphCLIEndToEnd(t *testing.T) {
	testEnv(t)
	mock := newGraphMock(t)
	acct := config.Account{Name: "work", Email: "alice@example.com", Protocol: config.ProtocolGraph, AuthMethod: config.AuthOAuth, Tenant: "consumers"}
	seedAccount(t, acct)
	seedToken(t, acct)

	t.Run("accounts", func(t *testing.T) {
		out, err := captureStdout(t, func() error { return cmdAccounts(nil) })
		if err != nil || !strings.Contains(out, "alice@example.com") {
			t.Fatalf("out=%q err=%v", out, err)
		}
	})

	t.Run("me", func(t *testing.T) {
		out, err := captureStdout(t, func() error { return cmdMe(nil) })
		if err != nil || !strings.Contains(out, "Alice") {
			t.Fatalf("out=%q err=%v", out, err)
		}
	})

	t.Run("folders", func(t *testing.T) {
		out, err := captureStdout(t, func() error { return cmdFolders(nil) })
		if err != nil || !strings.Contains(out, "Inbox") || !strings.Contains(out, "Archive") {
			t.Fatalf("out=%q err=%v", out, err)
		}
	})

	t.Run("list", func(t *testing.T) {
		out, err := captureStdout(t, func() error { return cmdList(nil) })
		if err != nil || !strings.Contains(out, "Quarterly report") {
			t.Fatalf("out=%q err=%v", out, err)
		}
		method, path, _, _ := mock.request()
		if method != http.MethodGet || path != "/v1.0/me/mailFolders/inbox/messages" {
			t.Errorf("request = %s %s", method, path)
		}
	})

	t.Run("list unread folder", func(t *testing.T) {
		_, err := captureStdout(t, func() error { return cmdList([]string{"--folder", "archive", "--unread", "--top", "3"}) })
		if err != nil {
			t.Fatal(err)
		}
		_, path, query, _ := mock.request()
		if path != "/v1.0/me/mailFolders/archive/messages" || !strings.Contains(query, "%24filter=isRead+eq+false") {
			t.Errorf("request = %s?%s", path, query)
		}
	})

	t.Run("search", func(t *testing.T) {
		out, err := captureStdout(t, func() error { return cmdSearch([]string{"budget"}) })
		if err != nil || !strings.Contains(out, "Quarterly report") {
			t.Fatalf("out=%q err=%v", out, err)
		}
		_, path, query, _ := mock.request()
		if path != "/v1.0/me/messages" || !strings.Contains(query, "%24search=%22budget%22") {
			t.Errorf("request = %s?%s", path, query)
		}
	})

	t.Run("read html", func(t *testing.T) {
		out, err := captureStdout(t, func() error { return cmdRead([]string{"msg1", "--html"}) })
		if err != nil || !strings.Contains(out, "<b>Alice</b>") {
			t.Fatalf("out=%q err=%v", out, err)
		}
	})

	t.Run("read text strips html", func(t *testing.T) {
		out, err := captureStdout(t, func() error { return cmdRead([]string{"msg1"}) })
		if err != nil || !strings.Contains(out, "Hello") || strings.Contains(out, "<b>") {
			t.Fatalf("out=%q err=%v", out, err)
		}
	})

	t.Run("send with attachment", func(t *testing.T) {
		dir := t.TempDir()
		att := filepath.Join(dir, "notes.txt")
		if err := os.WriteFile(att, []byte("attachment body"), 0o600); err != nil {
			t.Fatal(err)
		}
		out, err := captureStdout(t, func() error {
			return cmdSend([]string{"--to", "bob@example.com,carol@example.com", "--cc", "dave@example.com", "--subject", "Hello", "--body", "Body text", "--attach", att})
		})
		if err != nil || !strings.Contains(out, "sent") {
			t.Fatalf("out=%q err=%v", out, err)
		}
		method, path, _, body := mock.request()
		if method != http.MethodPost || path != "/v1.0/me/sendMail" {
			t.Fatalf("request = %s %s", method, path)
		}
		var payload map[string]any
		if err := json.Unmarshal(body, &payload); err != nil {
			t.Fatal(err)
		}
		msg := payload["message"].(map[string]any)
		if msg["subject"] != "Hello" || len(msg["toRecipients"].([]any)) != 2 {
			t.Errorf("payload = %v", msg)
		}
		if len(msg["attachments"].([]any)) != 1 {
			t.Errorf("attachments missing: %v", msg)
		}
	})

	t.Run("reply and reply-all and forward", func(t *testing.T) {
		for _, tc := range []struct {
			args []string
			path string
		}{
			{[]string{"msg1", "--body", "thanks"}, "/v1.0/me/messages/msg1/reply"},
			{[]string{"msg1", "--all", "--body", "thanks"}, "/v1.0/me/messages/msg1/replyAll"},
			{[]string{"msg1", "--to", "x@y.com", "--body", "fyi"}, "/v1.0/me/messages/msg1/forward"},
		} {
			var fn func() error
			switch {
			case strings.Contains(tc.path, "forward"):
				fn = func() error { return cmdForward(tc.args) }
			default:
				fn = func() error { return cmdReply(tc.args) }
			}
			if _, err := captureStdout(t, fn); err != nil {
				t.Fatalf("%v: %v", tc.path, err)
			}
			method, path, _, _ := mock.request()
			if method != http.MethodPost || path != tc.path {
				t.Errorf("request = %s %s, want %s", method, path, tc.path)
			}
		}
	})

	t.Run("move", func(t *testing.T) {
		if _, err := captureStdout(t, func() error { return cmdMove([]string{"msg1", "archive"}) }); err != nil {
			t.Fatal(err)
		}
		_, path, _, body := mock.request()
		if path != "/v1.0/me/messages/msg1/move" || !strings.Contains(string(body), `"destinationId":"archive"`) {
			t.Errorf("path=%s body=%s", path, body)
		}
	})

	t.Run("delete soft and permanent", func(t *testing.T) {
		if _, err := captureStdout(t, func() error { return cmdDelete([]string{"msg1"}) }); err != nil {
			t.Fatal(err)
		}
		_, path, _, body := mock.request()
		if path != "/v1.0/me/messages/msg1/move" || !strings.Contains(string(body), "deleteditems") {
			t.Errorf("soft delete path=%s body=%s", path, body)
		}
		if _, err := captureStdout(t, func() error { return cmdDelete([]string{"msg1", "--permanent"}) }); err != nil {
			t.Fatal(err)
		}
		method, path, _, _ := mock.request()
		if method != http.MethodDelete || path != "/v1.0/me/messages/msg1" {
			t.Errorf("permanent delete = %s %s", method, path)
		}
	})

	t.Run("mark read and unread", func(t *testing.T) {
		if _, err := captureStdout(t, func() error { return cmdMark([]string{"msg1"}) }); err != nil {
			t.Fatal(err)
		}
		_, path, _, body := mock.request()
		if path != "/v1.0/me/messages/msg1" || !strings.Contains(string(body), `"isRead":true`) {
			t.Errorf("mark read path=%s body=%s", path, body)
		}
		if _, err := captureStdout(t, func() error { return cmdMark([]string{"msg1", "--unread"}) }); err != nil {
			t.Fatal(err)
		}
		_, _, _, body = mock.request()
		if !strings.Contains(string(body), `"isRead":false`) {
			t.Errorf("mark unread body=%s", body)
		}
	})

	t.Run("attachments list and save", func(t *testing.T) {
		out, err := captureStdout(t, func() error { return cmdAttachments([]string{"msg1"}) })
		if err != nil || !strings.Contains(out, "report.txt") {
			t.Fatalf("out=%q err=%v", out, err)
		}
		dir := t.TempDir()
		out, err = captureStdout(t, func() error { return cmdAttachments([]string{"msg1", "--save", dir}) })
		if err != nil {
			t.Fatal(err)
		}
		saved := filepath.Join(dir, "report.txt")
		if data, err := os.ReadFile(saved); err != nil || string(data) != "hello" {
			t.Fatalf("saved attachment: %q err=%v (out=%q)", data, err, out)
		}
	})

	t.Run("json output", func(t *testing.T) {
		out, err := captureStdout(t, func() error { return cmdFolders([]string{"--json"}) })
		if err != nil || !strings.Contains(out, `"displayName": "Inbox"`) {
			t.Fatalf("out=%q err=%v", out, err)
		}
	})
}
