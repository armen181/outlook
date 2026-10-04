package auth

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"outlookgo/internal/config"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRefreshAndEnsureValid(t *testing.T) {
	t.Setenv("OUTLOOKGO_CONFIG_DIR", t.TempDir())
	m := newMockAuthority(t, "common")
	m.queueToken(successToken())
	acct := testAccount(m.srv.URL)

	// Expired stored token with a refresh token.
	if err := SaveToken(acct.Key(), &Token{
		AccessToken:  "OLD",
		RefreshToken: "OLD-REFRESH",
		ExpiresAt:    time.Now().Add(-time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	tok, err := EnsureValid(context.Background(), acct, GraphScopes())
	if err != nil {
		t.Fatal(err)
	}
	if tok.AccessToken != "ACCESS-TOKEN" {
		t.Fatalf("token = %+v", tok)
	}
	req := m.lastRequest()
	if req.Get("grant_type") != "refresh_token" || req.Get("refresh_token") != "OLD-REFRESH" {
		t.Errorf("refresh request = %v", req)
	}

	// A second call must use the still-valid cached token (no new request).
	before := len(m.requests())
	if _, err := EnsureValid(context.Background(), acct, GraphScopes()); err != nil {
		t.Fatal(err)
	}
	if len(m.requests()) != before {
		t.Error("valid token triggered an unnecessary refresh")
	}
}

func TestEnsureValidNotSignedIn(t *testing.T) {
	t.Setenv("OUTLOOKGO_CONFIG_DIR", t.TempDir())
	_, err := EnsureValid(context.Background(), config.Account{Email: "nobody@example.com"}, GraphScopes())
	if err == nil || !strings.Contains(err.Error(), "not signed in") {
		t.Fatalf("err = %v", err)
	}
}

func TestRefreshWithoutRefreshToken(t *testing.T) {
	t.Setenv("OUTLOOKGO_CONFIG_DIR", t.TempDir())
	_, err := Refresh(context.Background(), config.Account{Email: "x@y.com"}, &Token{AccessToken: "a"}, nil)
	if err == nil || !strings.Contains(err.Error(), "no refresh token") {
		t.Fatalf("err = %v", err)
	}
}

func TestTokenSourceTransportRefreshesOn401(t *testing.T) {
	t.Setenv("OUTLOOKGO_CONFIG_DIR", t.TempDir())
	m := newMockAuthority(t, "common")
	m.queueToken(successToken())
	acct := testAccount(m.srv.URL)

	// Seed a token that is currently valid, so the first request goes out with it.
	if err := SaveToken(acct.Key(), &Token{
		AccessToken:  "STALE",
		RefreshToken: "R1",
		ExpiresAt:    time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}

	var seen []string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Header.Get("Authorization"))
		if len(seen) == 1 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		io.WriteString(w, `{"ok":true}`)
	}))
	defer api.Close()

	client := NewHTTPClient(acct, GraphScopes())
	resp, err := client.Get(api.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if len(seen) != 2 || seen[0] != "Bearer STALE" || seen[1] != "Bearer ACCESS-TOKEN" {
		t.Fatalf("authorization headers = %v", seen)
	}
}

func TestLoadTokenCorrupt(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("OUTLOOKGO_CONFIG_DIR", dir)
	if err := os.MkdirAll(dir+"/tokens", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/tokens/bad@example.com.json", []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadToken("bad@example.com"); err == nil {
		t.Fatal("expected parse error")
	}
}

func TestCloudURLAuthority(t *testing.T) {
	acct := config.Account{Email: "a@b.com", Cloud: "https://login.example.gov/", Tenant: "custom"}
	if got := acct.Authority(); got != "https://login.example.gov/custom" {
		t.Errorf("authority = %q", got)
	}
}

func TestDefaultClientID(t *testing.T) {
	if got := ClientIDFor(config.Account{Email: "a@b.com"}); got != DefaultClientID {
		t.Errorf("client id = %q", got)
	}
	if got := ClientIDFor(config.Account{Email: "a@b.com", ClientID: "mine"}); got != "mine" {
		t.Errorf("client id = %q", got)
	}
}

func TestGraphScopesContent(t *testing.T) {
	scopes := GraphScopes()
	joined := strings.Join(scopes, " ")
	for _, want := range []string{"offline_access", "User.Read", "https://graph.microsoft.com/Mail.ReadWrite", "https://graph.microsoft.com/Mail.Send"} {
		if !strings.Contains(joined, want) {
			t.Errorf("scopes %v missing %q", scopes, want)
		}
	}
}

// safeBuffer is a concurrency-safe buffer for capturing PKCELogin output.
type safeBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *safeBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *safeBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
