package main

import (
	"os"
	"outlookgo/internal/config"
	"outlookgo/internal/graph"
	"path/filepath"
	"strings"
	"testing"
)

func TestSplitAccountAndLookalikeIDs(t *testing.T) {
	cfg := &config.Config{Accounts: []config.Account{
		{Name: "work", Email: "a@corp.com"},
		{Name: "home", Email: "b@outlook.com"},
	}, DefaultAccount: "a@corp.com"}

	ref, rest := splitAccount(cfg, []string{"work", "msg-1"}, 1)
	if ref != "work" || len(rest) != 1 || rest[0] != "msg-1" {
		t.Errorf("splitAccount = %q %v", ref, rest)
	}

	// A numeric UID must not be mistaken for an account.
	ref, rest = splitAccount(cfg, []string{"1234", "extra"}, 1)
	if ref != "" || len(rest) != 2 {
		t.Errorf("uid consumed as account: %q %v", ref, rest)
	}

	if !looksLikeID("1234") || !looksLikeID(strings.Repeat("A", 30)) || looksLikeID("work") {
		t.Error("looksLikeID misclassified")
	}
}

func TestParseListAndTruncate(t *testing.T) {
	got := parseList(" a@b.com , c@d.com ,, ")
	if len(got) != 2 || got[0] != "a@b.com" || got[1] != "c@d.com" {
		t.Errorf("parseList = %v", got)
	}
	if truncate("short", 10) != "short" {
		t.Error("truncate changed a short string")
	}
	if got := truncate("abcdefghij", 5); len([]rune(got)) != 5 || !strings.HasSuffix(got, "…") {
		t.Errorf("truncate = %q", got)
	}
}

func TestReadBody(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "body.txt")
	if err := os.WriteFile(path, []byte("from file"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := readBody("", path); err != nil || got != "from file" {
		t.Errorf("readBody file = %q err=%v", got, err)
	}
	if got, err := readBody("inline", ""); err != nil || got != "inline" {
		t.Errorf("readBody inline = %q err=%v", got, err)
	}
}

func TestGuessContentType(t *testing.T) {
	cases := map[string]string{
		"a.txt": "text/plain", "b.html": "text/html", "c.pdf": "application/pdf",
		"d.PNG": "image/png", "e.bin": "application/octet-stream",
	}
	for path, want := range cases {
		if got := guessContentType(path); got != want {
			t.Errorf("guessContentType(%q) = %q", path, got)
		}
	}
}

func TestParseInterspersed(t *testing.T) {
	fs, account, jsonOut, folder := flagSet("test")
	err := parseInterspersed(fs, []string{"msg-1", "--account", "work", "--json", "--folder=archive"})
	if err != nil {
		t.Fatal(err)
	}
	if *account != "work" || !*jsonOut || *folder != "archive" {
		t.Errorf("flags = %q %v %q", *account, *jsonOut, *folder)
	}
	if len(fs.Args()) != 1 || fs.Args()[0] != "msg-1" {
		t.Errorf("positional = %v", fs.Args())
	}
}

func TestStripHTMLMain(t *testing.T) {
	if got := stripHTML("<p>a</p><br/>b"); strings.Contains(got, "<") || !strings.Contains(got, "a") {
		t.Errorf("stripHTML = %q", got)
	}
}

func TestHeaderAddress(t *testing.T) {
	if got := headerAddress(nil); got != "" {
		t.Errorf("nil = %q", got)
	}
	if got := headerAddress(&graph.Recipient{EmailAddress: graph.EmailAddress{Address: "a@b.com"}}); got != "a@b.com" {
		t.Errorf("bare = %q", got)
	}
	named := &graph.Recipient{EmailAddress: graph.EmailAddress{Name: "Alice", Address: "a@b.com"}}
	if got := headerAddress(named); got != "Alice <a@b.com>" {
		t.Errorf("named = %q", got)
	}
}

func TestReadBodyStdin(t *testing.T) {
	got, err := withStdinValue(t, "piped body\n", func() (string, error) { return readBody("-", "") })
	if err != nil || !strings.Contains(got, "piped body") {
		t.Fatalf("body = %q err=%v", got, err)
	}
}
