package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"outlookgo/internal/config"
	"path/filepath"
	"strings"
	"testing"
)

func TestFailedDownloadIsReported(t *testing.T) {
	testConfigDir(t)
	acct := graphAccount()
	seedToken(t, acct)
	h := testHandler(newTestServer(t, acct))
	fx := newGraphFixture(t)
	url := "/api/mail/attachment?id=msg1&attId=att1&name=" + "R%C3%A9sum%C3%A9%0A%22x%22.pdf" + "&account=" + acct.Email

	rec := doRaw(t, h, "GET", url)
	if rec.Code != 200 || rec.Body.String() != "hello" {
		t.Fatalf("download: %d %q", rec.Code, rec.Body)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment;") || !strings.Contains(cd, "filename*=utf-8''R%C3%A9sum%C3%A9") {
		t.Errorf("Content-Disposition = %q", cd)
	}
	fx.setFail("/attachments/")
	if rec := doRaw(t, h, "GET", url); rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "simulated failure") {
		t.Errorf("failed download: %d %q", rec.Code, rec.Body)
	}
}

func TestMissingAttachmentListIsNotCached(t *testing.T) {
	testConfigDir(t)
	acct := graphAccount()
	seedToken(t, acct)
	h := testHandler(newTestServer(t, acct))
	fx := newGraphFixture(t)
	url := "/api/mail/message?id=msg1&account=" + acct.Email

	fx.setFail("/attachments")
	code, body := doJSON(t, h, "GET", url, nil)
	if code != 200 || body["html"] == "" || body["attachmentsError"] == nil {
		t.Fatalf("message without attachment list: %d %v", code, body)
	}
	fx.setFail("")
	if _, body = doJSON(t, h, "GET", url, nil); body["cached"] == true || len(body["attachments"].([]any)) != 1 {
		t.Errorf("the incomplete message was cached: %v", body)
	}
}

func TestIMAPUnreadFilter(t *testing.T) {
	testConfigDir(t)
	acct, _ := imapAccount(t)
	h := testHandler(newTestServer(t, acct))
	url := "/api/mail/messages?folder=inbox&unread=1&refresh=1&account=" + acct.Email
	if _, body := doJSON(t, h, "GET", url, nil); len(body["messages"].([]any)) != 1 {
		t.Fatalf("unread = %v", body["messages"])
	}
	doJSON(t, h, "POST", "/api/mail/action", map[string]any{"account": acct.Email, "folder": "inbox", "ids": []string{"1"}, "action": "read"})
	_, body := doJSON(t, h, "GET", url, nil)
	if list, ok := body["messages"].([]any); !ok || len(list) != 0 {
		t.Errorf("a read message is listed as unread: %v", body["messages"])
	}
}

func TestIMAPBodiesAreCachedPerFolder(t *testing.T) {
	testConfigDir(t)
	acct, _ := imapAccount(t)
	h := testHandler(newTestServer(t, acct))
	url := "/api/mail/message?id=1&account=" + acct.Email + "&folder="
	if _, body := doJSON(t, h, "GET", url+"inbox", nil); body["subject"] != "IMAP API test" {
		t.Fatalf("inbox message = %v", body)
	}
	// Message numbers restart in every folder: Archive has no message 1.
	if code, body := doJSON(t, h, "GET", url+"Archive", nil); code == 200 {
		t.Errorf("Archive shows the inbox message: %v", body["subject"])
	}
}

func TestSettingsHookReportsOldAndNew(t *testing.T) {
	testConfigDir(t)
	s := newTestServer(t)
	h := testHandler(s)
	var calls []config.MCPSettings
	s.OnSettingsChange(func(old, now config.Settings) {
		if old.MCP.Enabled != now.MCP.Enabled || old.MCP.Port != now.MCP.Port {
			calls = append(calls, now.MCP)
		}
	})
	put := func(section string, v map[string]any) {
		t.Helper()
		if code, body := doJSON(t, h, "PUT", "/api/settings", map[string]any{section: v}); code != 200 {
			t.Fatalf("%s: %d %v", section, code, body)
		}
	}
	put("appearance", map[string]any{"theme": "dark"})
	put("mcp", map[string]any{"enabled": true})
	put("mail", map[string]any{"cacheMinutes": 7})
	put("mcp", map[string]any{"port": 9200})
	put("mcp", map[string]any{"enabled": false})
	if got := fmt.Sprint(len(calls)); got != "3" || !calls[0].Enabled || calls[1].Port != 9200 || calls[2].Enabled {
		t.Errorf("listener changes = %+v, want on, port, off", calls)
	}
	if code, _ := doJSON(t, h, "PUT", "/api/settings", map[string]any{"mcp": map[string]any{"enabled": true, "port": 1}}); code != 400 || len(calls) != 3 {
		t.Errorf("rejected settings: code %d, %d listener changes", code, len(calls))
	}
}

func TestSaveAttachmentToDownloads(t *testing.T) {
	testConfigDir(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)
	h := testHandler(s)
	fx := newGraphFixture(t)
	save := func(name string) (int, map[string]any) {
		return doJSON(t, h, "POST", "/api/mail/attachment/save", map[string]any{"account": acct.Email, "id": "msg1", "attId": "att1", "name": name})
	}
	if code, _ := save("a.txt"); code != http.StatusNotFound {
		t.Errorf("saving without a desktop shell: %d", code)
	}
	dir := filepath.Join(t.TempDir(), "Downloads")
	s.SetDownloadsDir(dir)
	for _, tc := range []struct{ name, want string }{
		{"report.txt", "report.txt"},
		{"report.txt", "report (1).txt"},
		{"../../.bashrc", "bashrc"},
		{"a/b\\c\x00\n.pdf", "c.pdf"},
		{"", "attachment"},
		{strings.Repeat("é", 300) + ".pdf", strings.Repeat("é", 98) + ".pdf"},
	} {
		code, body := save(tc.name)
		if code != 200 || body["name"] != tc.want {
			t.Errorf("save %q = %d %v, want %q", tc.name, code, body, tc.want)
			continue
		}
		if data, err := os.ReadFile(filepath.Join(dir, tc.want)); err != nil || string(data) != "hello" {
			t.Errorf("%s: %q, %v", tc.want, data, err)
		}
	}
	before, _ := os.ReadDir(dir)
	fx.setFail("/attachments/")
	if code, body := save("broken.txt"); code != http.StatusBadGateway {
		t.Errorf("failed save = %d %v", code, body)
	}
	if after, _ := os.ReadDir(dir); len(after) != len(before) {
		t.Error("a failed download left a file behind")
	}
}

func TestDesktopBrowserSignInUsesDeviceCode(t *testing.T) {
	testConfigDir(t)
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"device_code":"D","user_code":"ABC-123","verification_uri":"https://login.example/device","interval":5,"expires_in":900}`)
	}))
	defer idp.Close()
	s := New(&config.Config{})
	status := 0
	var body map[string]any
	done := make(chan struct{})
	// The desktop window has no port a browser could return to.
	s.SchemeHandler(context.Background())("POST", "outlookgo://app/api/auth/pkce/start", []byte(`{"email":"a@b.c","clientId":"graph","cloud":"`+idp.URL+`"}`),
		func(st int, _ http.Header, data []byte) { status = st; _ = json.Unmarshal(data, &body); close(done) })
	<-done
	if status != 200 || body["userCode"] != "ABC-123" {
		t.Errorf("sign-in from the desktop window: %d %v", status, body)
	}
}

func TestSchemeRepliesKeepStatusAndHeaders(t *testing.T) {
	testConfigDir(t)
	s := New(&config.Config{})
	get := func(uri string) (status int, header http.Header, body string) {
		done := make(chan struct{})
		s.SchemeHandler(context.Background())("GET", uri, nil, func(st int, h http.Header, data []byte) {
			status, header, body = st, h, string(data)
			close(done)
		})
		<-done
		return
	}
	if status, _, body := get("outlookgo://app/api/mail/folders"); status != 400 || !strings.Contains(body, "no accounts") {
		t.Errorf("error reply = %d %q", status, body)
	}
	if status, header, _ := get("outlookgo://app/index.html"); status != 200 || !strings.Contains(header.Get("Content-Security-Policy"), "script-src") {
		t.Errorf("page = %d, policy %q", status, header.Get("Content-Security-Policy"))
	}
}
