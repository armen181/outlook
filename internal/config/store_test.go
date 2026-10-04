package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDirEnvPrecedence(t *testing.T) {
	base := t.TempDir()
	t.Setenv("OUTLOOKGO_CONFIG_DIR", "")
	t.Setenv("XDG_CONFIG_HOME", base)

	dir, err := Dir()
	if err != nil {
		t.Fatal(err)
	}
	if dir != filepath.Join(base, "outlookgo") {
		t.Errorf("Dir = %q", dir)
	}
	path, err := Path()
	if err != nil || path != filepath.Join(base, "outlookgo", "config.json") {
		t.Errorf("Path = %q err=%v", path, err)
	}
	tokens, err := TokensDir()
	if err != nil || tokens != filepath.Join(base, "outlookgo", "tokens") {
		t.Errorf("TokensDir = %q err=%v", tokens, err)
	}

	t.Setenv("OUTLOOKGO_CONFIG_DIR", filepath.Join(base, "explicit"))
	dir, err = Dir()
	if err != nil || dir != filepath.Join(base, "explicit") {
		t.Errorf("Dir override = %q err=%v", dir, err)
	}
}

func TestLoadMissingAndCorrupt(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("OUTLOOKGO_CONFIG_DIR", dir)

	cfg, err := Load()
	if err != nil || len(cfg.Accounts) != 0 {
		t.Fatalf("missing config: %+v err=%v", cfg, err)
	}

	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "parse") {
		t.Fatalf("corrupt config err = %v", err)
	}
}

func TestSaveError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root: permission bits are not enforced")
	}
	dir := t.TempDir()
	t.Setenv("OUTLOOKGO_CONFIG_DIR", dir)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	cfg := &Config{Accounts: []Account{{Email: "a@b.com"}}}
	if err := cfg.Save(); err == nil {
		t.Fatal("expected write error")
	}
}

func TestFindVariants(t *testing.T) {
	cfg := &Config{}
	if _, err := cfg.Find(""); err == nil {
		t.Error("empty config should error")
	}

	cfg = &Config{Accounts: []Account{{Name: "one", Email: "one@x.com"}, {Name: "two", Email: "two@x.com"}}}
	if a, err := cfg.Find(""); err != nil || a.Email != "one@x.com" {
		t.Errorf("default (first) = %+v err=%v", a, err)
	}
	if a, err := cfg.Find("-"); err != nil || a.Email != "one@x.com" {
		t.Errorf(`"-" = %+v err=%v`, a, err)
	}
	if a, err := cfg.Find("TWO@X.COM"); err != nil || a.Email != "two@x.com" {
		t.Errorf("email lookup = %+v err=%v", a, err)
	}
	if _, err := cfg.Find("missing"); err == nil {
		t.Error("unknown ref should error")
	}

	cfg.DefaultAccount = "two@x.com"
	if a, err := cfg.Find(""); err != nil || a.Email != "two@x.com" {
		t.Errorf("configured default = %+v err=%v", a, err)
	}
	// A stale default falls back to the first account.
	cfg.DefaultAccount = "gone@x.com"
	if a, err := cfg.Find(""); err != nil || a.Email != "one@x.com" {
		t.Errorf("stale default = %+v err=%v", a, err)
	}
}

func TestAddOrUpdateReplaceAndRemoveDefault(t *testing.T) {
	cfg := &Config{}
	cfg.AddOrUpdate(Account{Name: "one", Email: "one@x.com"})
	if cfg.DefaultAccount != "one@x.com" {
		t.Errorf("first account should become default, got %q", cfg.DefaultAccount)
	}
	cfg.AddOrUpdate(Account{Name: "two", Email: "two@x.com"})
	cfg.AddOrUpdate(Account{Name: "renamed", Email: "one@x.com", Protocol: ProtocolIMAP})

	if len(cfg.Accounts) != 2 {
		t.Fatalf("accounts = %d", len(cfg.Accounts))
	}
	if cfg.Accounts[0].Name != "renamed" || cfg.Accounts[0].Protocol != ProtocolIMAP {
		t.Errorf("update failed: %+v", cfg.Accounts[0])
	}

	if !cfg.Remove("one@x.com") {
		t.Fatal("remove failed")
	}
	if cfg.DefaultAccount != "two@x.com" {
		t.Errorf("default after removing default = %q", cfg.DefaultAccount)
	}
	if cfg.Remove("nobody@x.com") {
		t.Error("removing an unknown account should return false")
	}

	cfg.Remove("two@x.com")
	if cfg.DefaultAccount != "" {
		t.Errorf("default should be empty, got %q", cfg.DefaultAccount)
	}
}

func TestKeyEmptyEmail(t *testing.T) {
	a := Account{}
	if got := a.Key(); got != "account" {
		t.Errorf("Key = %q", got)
	}
}

func TestCloudBaseAll(t *testing.T) {
	cases := map[string]string{
		"":           "https://login.microsoftonline.com",
		"public":     "https://login.microsoftonline.com",
		"global":     "https://login.microsoftonline.com",
		"us":         "https://login.microsoftonline.us",
		"gov":        "https://login.microsoftonline.us",
		"cn":         "https://login.partner.microsoftonline.cn",
		"china":      "https://login.partner.microsoftonline.cn",
		"de":         "https://login.microsoftonline.de",
		"germany":    "https://login.microsoftonline.de",
		"nonsense":   "https://login.microsoftonline.com",
		"https://x/": "https://x",
		"http://y":   "http://y",
	}
	for cloud, want := range cases {
		if got := CloudBase(cloud); got != want {
			t.Errorf("CloudBase(%q) = %q, want %q", cloud, got, want)
		}
	}
}

func TestTenantOrDefault(t *testing.T) {
	if got := (&Account{}).TenantOrDefault(); got != "common" {
		t.Errorf("tenant = %q", got)
	}
	if got := (&Account{Tenant: "consumers"}).TenantOrDefault(); got != "consumers" {
		t.Errorf("tenant = %q", got)
	}
}
