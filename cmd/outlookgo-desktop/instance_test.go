package main

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestStaleLockIsReclaimed(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	path := lockPath()
	// Simulate a crashed instance: a socket file nobody listens on.
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	addr, err := net.ResolveUnixAddr("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.ListenUnix("unix", addr)
	if err != nil {
		t.Fatal(err)
	}
	ln.SetUnlinkOnClose(false) // a crash never unlinks the socket either
	ln.Close()
	// The listener is gone but the socket file remains — exactly the leftover
	// a crashed instance leaves behind.
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected a leftover socket: %v", err)
	}

	lock, err := acquireInstanceLock()
	if err != nil {
		t.Fatalf("stale lock must be reclaimed, got %v", err)
	}
	defer lock.Close()

	// A second acquisition while held must still fail.
	if _, err := acquireInstanceLock(); err == nil {
		t.Fatal("a live instance must not be replaced")
	}
}
