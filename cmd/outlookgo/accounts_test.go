package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"outlookgo/internal/config"
	"outlookgo/internal/server"
)

func TestAccountsJSONAndLogoutUnknown(t *testing.T) {
	testEnv(t)
	seedAccount(t, config.Account{Email: "json@example.com", Protocol: config.ProtocolGraph})

	out, err := captureStdout(t, func() error { return cmdAccounts([]string{"--json"}) })
	if err != nil || !strings.Contains(out, `"json@example.com"`) {
		t.Fatalf("out=%q err=%v", out, err)
	}
	if err := cmdLogout([]string{"nobody@example.com"}); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("err = %v", err)
	}
}

// Signing out must not leave the mail of the account on the disk.
func TestLogoutRemovesOfflineMail(t *testing.T) {
	dir := testEnv(t)
	newGraphMock(t)
	acct := config.Account{Email: "alice@example.com", Protocol: config.ProtocolGraph, AuthMethod: config.AuthOAuth}
	seedAccount(t, acct)
	seedToken(t, acct)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	srv, rec := server.New(cfg), httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/mail/folders", nil)
	req.Header.Set("X-Auth-Token", srv.SessionToken())
	srv.Handler().ServeHTTP(rec, req)
	if len(cachedFiles(t, dir)) == 0 {
		t.Fatalf("nothing was cached (status %d: %s)", rec.Code, rec.Body)
	}
	if _, err := captureStdout(t, func() error { return cmdLogout([]string{acct.Email}) }); err != nil {
		t.Fatal(err)
	}
	if left := cachedFiles(t, dir); len(left) != 0 {
		t.Errorf("still on disk: %v", left)
	}
}

func cachedFiles(t *testing.T, dir string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.Contains(path, "cache") {
			files = append(files, path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}
