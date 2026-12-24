package config

import (
	"bytes"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestWriteFileAtomicConcurrentWriters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "data.json")
	a, b := bytes.Repeat([]byte("a"), 64<<10), bytes.Repeat([]byte("b"), 32<<10)

	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		payload := a
		if i%2 == 1 {
			payload = b
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := WriteFileAtomic(path, payload); err != nil {
				t.Errorf("concurrent write: %v", err)
			}
		}()
	}
	wg.Wait()

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, a) && !bytes.Equal(got, b) {
		t.Errorf("file mixes two writers (%d bytes)", len(got))
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", info.Mode().Perm())
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Errorf("temporary files left behind: %v", entries)
	}
}

func TestFindReturnsStableCopy(t *testing.T) {
	c := &Config{Accounts: []Account{{Email: "a@x.com"}, {Email: "b@x.com"}}}
	acct, err := c.Find("a@x.com")
	if err != nil {
		t.Fatal(err)
	}
	// A request holding the first account must not silently switch to the second
	// one when the first is signed out meanwhile.
	c.Remove("a@x.com")
	if acct.Email != "a@x.com" {
		t.Errorf("held account changed to %q", acct.Email)
	}
}

func TestRemoveDefaultByOtherReference(t *testing.T) {
	c := &Config{DefaultAccount: "a@x.com", Accounts: []Account{{Name: "work", Email: "a@x.com"}, {Email: "b@x.com"}}}
	if !c.Remove("work") {
		t.Fatal("not removed")
	}
	if c.DefaultAccount != "b@x.com" {
		t.Errorf("default = %q, want the remaining account", c.DefaultAccount)
	}
}

func TestMCPPortSetting(t *testing.T) {
	for _, tc := range []struct {
		name    string
		port    int
		want    int
		wantErr bool
	}{
		{"default", DefaultSettings().MCP.Port, DefaultMCPPort, false},
		{"unset falls back", 0, DefaultMCPPort, false},
		{"custom", 9123, 9123, false},
		{"privileged", 80, 0, true},
		{"too large", 70000, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := DefaultSettings()
			s.MCP.Port = tc.port
			c := &Config{}
			err := c.SetSettings(s)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if err == nil && c.EffectiveSettings().MCP.Port != tc.want {
				t.Errorf("port = %d, want %d", c.EffectiveSettings().MCP.Port, tc.want)
			}
		})
	}
}
