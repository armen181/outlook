package auth

import (
	"testing"
	"time"

	"outlookgo/internal/config"
)

func TestTokenStore(t *testing.T) {
	t.Setenv("OUTLOOKGO_CONFIG_DIR", t.TempDir())

	tok := &Token{
		AccessToken:  "access",
		RefreshToken: "refresh",
		TokenType:    "Bearer",
		ExpiresAt:    time.Now().Add(time.Hour).Truncate(time.Second),
	}
	if err := SaveToken("user@example.com", tok); err != nil {
		t.Fatal(err)
	}
	got, err := LoadToken("user@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if got.AccessToken != "access" || got.RefreshToken != "refresh" {
		t.Errorf("token = %+v", got)
	}
	if !got.Valid() {
		t.Error("token should be valid")
	}
	if err := DeleteToken("user@example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadToken("user@example.com"); err == nil {
		t.Error("expected error after delete")
	}
}

func TestTokenValidity(t *testing.T) {
	expired := &Token{AccessToken: "x", ExpiresAt: time.Now().Add(-time.Minute)}
	if expired.Valid() {
		t.Error("expired token reported valid")
	}
	nearExpiry := &Token{AccessToken: "x", ExpiresAt: time.Now().Add(30 * time.Second)}
	if nearExpiry.Valid() {
		t.Error("token expiring within a minute should be treated as stale")
	}
}

func TestScopesFor(t *testing.T) {
	graphAcct := config.Account{Email: "a@b.com", Protocol: config.ProtocolGraph}
	if s := ScopesFor(graphAcct); len(s) == 0 || s[len(s)-1] != "https://graph.microsoft.com/Mail.Send" {
		t.Errorf("graph scopes = %v", s)
	}
	imapAcct := config.Account{Email: "a@b.com", Protocol: config.ProtocolIMAP}
	if s := ScopesFor(imapAcct); len(s) == 0 || s[3] != "https://outlook.office.com/IMAP.AccessAsUser.All" {
		t.Errorf("imap scopes = %v", s)
	}
	custom := config.Account{Email: "a@b.com", Scopes: []string{"X"}}
	if s := ScopesFor(custom); len(s) != 1 || s[0] != "X" {
		t.Errorf("custom scopes = %v", s)
	}
}
