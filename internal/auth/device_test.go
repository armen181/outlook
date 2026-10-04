package auth

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"time"
)

func TestDeviceCodeLoginSuccess(t *testing.T) {
	t.Setenv("OUTLOOKGO_CONFIG_DIR", t.TempDir())
	m := newMockAuthority(t, "common")
	m.queueToken(
		map[string]any{"error": "authorization_pending", "error_description": "waiting"},
		successToken(),
	)

	var out bytes.Buffer
	acct := testAccount(m.srv.URL)
	tok, err := DeviceCodeLogin(context.Background(), acct, GraphScopes(), &out)
	if err != nil {
		t.Fatal(err)
	}
	if tok.AccessToken != "ACCESS-TOKEN" || tok.RefreshToken != "REFRESH-TOKEN" {
		t.Fatalf("token = %+v", tok)
	}
	if !strings.Contains(out.String(), "ABCD-EFGH") {
		t.Errorf("output = %q", out.String())
	}

	// Token is persisted and reloadable.
	stored, err := LoadToken(acct.Key())
	if err != nil {
		t.Fatal(err)
	}
	if stored.AccessToken != "ACCESS-TOKEN" {
		t.Errorf("stored = %+v", stored)
	}

	reqs := m.requests()
	if len(reqs) != 3 {
		t.Fatalf("requests = %d", len(reqs))
	}
	if reqs[0].Get("client_id") != "test-client" || !strings.Contains(reqs[0].Get("scope"), "Mail.ReadWrite") {
		t.Errorf("devicecode request = %v", reqs[0])
	}
	if reqs[1].Get("grant_type") != "urn:ietf:params:oauth:grant-type:device_code" || reqs[1].Get("device_code") != "DEVCODE" {
		t.Errorf("poll request = %v", reqs[1])
	}
}

func TestDeviceCodeDeclined(t *testing.T) {
	t.Setenv("OUTLOOKGO_CONFIG_DIR", t.TempDir())
	m := newMockAuthority(t, "common")
	m.queueToken(map[string]any{"error": "authorization_declined", "error_description": "no"})
	_, err := DeviceCodeLogin(context.Background(), testAccount(m.srv.URL), GraphScopes(), io.Discard)
	if err == nil || !strings.Contains(err.Error(), "declined") {
		t.Fatalf("err = %v", err)
	}
}

func TestDeviceCodeExpired(t *testing.T) {
	t.Setenv("OUTLOOKGO_CONFIG_DIR", t.TempDir())
	m := newMockAuthority(t, "common")
	m.queueToken(map[string]any{"error": "expired_token"})
	_, err := DeviceCodeLogin(context.Background(), testAccount(m.srv.URL), GraphScopes(), io.Discard)
	if err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("err = %v", err)
	}
}

func TestDeviceCodeRequestError(t *testing.T) {
	t.Setenv("OUTLOOKGO_CONFIG_DIR", t.TempDir())
	m := newMockAuthority(t, "common")
	m.deviceResponse = map[string]any{"error": "invalid_client", "error_description": "bad app"}
	_, err := DeviceCodeLogin(context.Background(), testAccount(m.srv.URL), GraphScopes(), io.Discard)
	if err == nil || !strings.Contains(err.Error(), "invalid_client") {
		t.Fatalf("err = %v", err)
	}
}

func TestDeviceCodeContextCancel(t *testing.T) {
	t.Setenv("OUTLOOKGO_CONFIG_DIR", t.TempDir())
	m := newMockAuthority(t, "common")
	m.queueToken(map[string]any{"error": "authorization_pending"})
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_, err := DeviceCodeLogin(ctx, testAccount(m.srv.URL), GraphScopes(), io.Discard)
	if err == nil {
		t.Fatal("expected context error")
	}
}
