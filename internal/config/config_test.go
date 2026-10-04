package config

import (
	"path/filepath"
	"testing"
)

func TestKeySanitization(t *testing.T) {
	cases := map[string]string{
		"User@Example.com":    "user@example.com",
		"first.last+tag@x.io": "first.last+tag@x.io",
		"weird/name@x.com":    "weird_name@x.com",
	}
	for in, want := range cases {
		a := Account{Email: in}
		if got := a.Key(); got != want {
			t.Errorf("Key(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestConfigRoundTrip(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("OUTLOOKGO_CONFIG_DIR", filepath.Join(dir, "cfg"))

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.AddOrUpdate(Account{Name: "work", Email: "a@corp.com", Protocol: ProtocolGraph, AuthMethod: AuthOAuth})
	cfg.AddOrUpdate(Account{Name: "home", Email: "b@outlook.com", Protocol: ProtocolGraph, AuthMethod: AuthOAuth})
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}

	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Accounts) != 2 {
		t.Fatalf("expected 2 accounts, got %d", len(got.Accounts))
	}
	if got.DefaultAccount != "a@corp.com" {
		t.Errorf("default = %q", got.DefaultAccount)
	}
	acct, err := got.Find("home")
	if err != nil {
		t.Fatal(err)
	}
	if acct.Email != "b@outlook.com" {
		t.Errorf("Find(home) = %q", acct.Email)
	}
	if !got.Remove("b@outlook.com") {
		t.Error("Remove failed")
	}
	if len(got.Accounts) != 1 {
		t.Errorf("expected 1 account after remove, got %d", len(got.Accounts))
	}
}

func TestAuthority(t *testing.T) {
	a := Account{Email: "x@y.com", Tenant: "consumers"}
	if got := a.Authority(); got != "https://login.microsoftonline.com/consumers" {
		t.Errorf("Authority = %q", got)
	}
	a.Cloud = "cn"
	if got := a.Authority(); got != "https://login.partner.microsoftonline.cn/consumers" {
		t.Errorf("Authority (cn) = %q", got)
	}
	a.Tenant = ""
	if got := a.Authority(); got != "https://login.partner.microsoftonline.cn/common" {
		t.Errorf("Authority (default tenant) = %q", got)
	}
}
