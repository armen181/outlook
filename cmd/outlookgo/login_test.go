package main

import (
	"net/http"
	"net/url"
	"outlookgo/internal/auth"
	"outlookgo/internal/config"
	"outlookgo/internal/testutil"
	"strings"
	"testing"
	"time"
)

func TestLoginOAuthDeviceFlowIMAPDefaults(t *testing.T) {
	testEnv(t)
	authSrv := startCLIAuthority(t)
	authSrv.queue(oauthTokenResponse())

	out, err := captureStdout(t, func() error {
		return cmdLogin([]string{
			"work@contoso.com", "--protocol", "imap", "--auth", "oauth",
			"--tenant", "common", "--cloud", authSrv.srv.URL,
		})
	})
	if err != nil {
		t.Fatalf("login: %v (out=%q)", err, out)
	}
	if !strings.Contains(out, "configured") {
		t.Errorf("out = %q", out)
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	acct, err := cfg.Find("work@contoso.com")
	if err != nil {
		t.Fatal(err)
	}
	// IMAP OAuth defaults to Microsoft 365 endpoints.
	if acct.IMAPHost != "outlook.office365.com" || acct.IMAPPort != 993 {
		t.Errorf("imap defaults = %s:%d", acct.IMAPHost, acct.IMAPPort)
	}
	if acct.SMTPHost != "smtp.office365.com" || acct.SMTPPort != 587 {
		t.Errorf("smtp defaults = %s:%d", acct.SMTPHost, acct.SMTPPort)
	}

	tok, err := auth.LoadToken(acct.Key())
	if err != nil || tok.AccessToken != "CLI-ACCESS" {
		t.Fatalf("token = %+v err=%v", tok, err)
	}
	if len(authSrv.deviceRequests) < 2 {
		t.Fatalf("expected device and token requests, got %d", len(authSrv.deviceRequests))
	}
}
func TestLoginPKCEFlow(t *testing.T) {
	testEnv(t)
	authSrv := startCLIAuthority(t)
	authSrv.queue(oauthTokenResponse())
	newGraphMock(t) // serves /me for the post-login verification

	sc := startStreamCapture(t)
	done := make(chan error, 1)
	go func() {
		done <- cmdLogin([]string{"pkce@outlook.com", "--tenant", "consumers", "--flow", "pkce", "--cloud", authSrv.srv.URL})
	}()

	// Wait for the authorize URL, then play the browser.
	var redirect, state string
	testutil.WaitFor(t, 5*time.Second, "the authorize URL", func() bool {
		for _, line := range strings.Split(sc.String(), "\n") {
			line = strings.TrimSpace(line)
			if !strings.Contains(line, "/authorize?") {
				continue
			}
			u, err := url.Parse(line)
			if err != nil {
				t.Fatalf("authorize URL: %v", err)
			}
			redirect = u.Query().Get("redirect_uri")
			state = u.Query().Get("state")
			return true
		}
		return false
	})
	if redirect == "" {
		t.Fatalf("no authorize URL printed: %q", sc.String())
	}

	resp, err := http.Get(redirect + "?code=PKCE-CODE&state=" + url.QueryEscape(state))
	if err != nil {
		t.Fatalf("callback: %v", err)
	}
	resp.Body.Close()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("login: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("login timed out")
	}
	out := sc.stop()
	if !strings.Contains(out, "configured") {
		t.Errorf("out = %q", out)
	}
	if !strings.Contains(out, "Signed in as Alice <alice@example.com>") {
		t.Errorf("post-login verification missing: %q", out)
	}
}

// TestLoginVerificationFailureIsWarning ensures a failed Graph verification does
// not fail the login (e.g. offline machines).
func TestLoginVerificationFailureIsWarning(t *testing.T) {
	testEnv(t)
	t.Setenv("OUTLOOKGO_GRAPH_BASE", "http://127.0.0.1:1") // unreachable
	authSrv := startCLIAuthority(t)
	authSrv.queue(oauthTokenResponse())

	var loginErr error
	out, errOut, _ := captureAll(t, func() error {
		loginErr = cmdLogin([]string{"warn@outlook.com", "--tenant", "consumers", "--cloud", authSrv.srv.URL})
		return nil
	})
	if loginErr != nil {
		t.Fatalf("login should succeed despite verification failure: %v", loginErr)
	}
	if !strings.Contains(out, "configured") {
		t.Errorf("stdout = %q", out)
	}
	if !strings.Contains(errOut, "warning: could not verify") {
		t.Errorf("stderr = %q", errOut)
	}
}
func TestLoginErrors(t *testing.T) {
	testEnv(t)

	if err := cmdLogin([]string{"x@y.com", "--provider", "nope"}); err == nil || !strings.Contains(err.Error(), "unknown provider") {
		t.Errorf("err = %v", err)
	}
	if err := cmdLogin([]string{"x@y.com", "--auth", "password", "--protocol", "graph"}); err == nil || !strings.Contains(err.Error(), "only supported") {
		t.Errorf("err = %v", err)
	}
	if err := cmdLogin(nil); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Errorf("err = %v", err)
	}
}
func TestImapSecretOAuth(t *testing.T) {
	testEnv(t)
	acct := config.Account{Email: "oauthimap@example.com", Protocol: config.ProtocolIMAP, AuthMethod: config.AuthOAuth}
	if err := auth.SaveToken(acct.Key(), &auth.Token{
		AccessToken: "ACCESS-X", RefreshToken: "REFRESH-X", ExpiresAt: time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	secret, err := imapSecret(&acct)
	if err != nil || secret.AccessToken != "ACCESS-X" {
		t.Fatalf("secret = %+v err=%v", secret, err)
	}
}

func TestLoginPasswordFlowAndLogout(t *testing.T) {
	testEnv(t)
	out, err := captureStdout(t, func() error {
		return withStdin(t, "app-password\n", func() error {
			return cmdLogin([]string{"demo@gmail.com", "--protocol", "imap", "--provider", "gmail", "--auth", "password", "--name", "demo"})
		})
	})
	if err != nil || !strings.Contains(out, "configured") {
		t.Fatalf("login out=%q err=%v", out, err)
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	acct, err := cfg.Find("demo")
	if err != nil {
		t.Fatal(err)
	}
	if acct.IMAPHost != "imap.gmail.com" || acct.SMTPHost != "smtp.gmail.com" || acct.IMAPPort != 993 {
		t.Errorf("acct = %+v", acct)
	}

	tok, err := auth.LoadToken(acct.Key())
	if err != nil || tok.Password != "app-password" {
		t.Fatalf("stored token = %+v err=%v", tok, err)
	}

	if _, err := captureStdout(t, func() error { return cmdDefault([]string{"demo@gmail.com"}) }); err != nil {
		t.Fatal(err)
	}
	if _, err := captureStdout(t, func() error { return cmdLogout([]string{"demo@gmail.com"}) }); err != nil {
		t.Fatal(err)
	}
	cfg, _ = config.Load()
	if len(cfg.Accounts) != 0 {
		t.Errorf("account not removed: %+v", cfg.Accounts)
	}
}
