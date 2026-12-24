package main

import (
	"net"
	"os"
	"outlookgo/internal/testutil"
	"path/filepath"
	"testing"
	"time"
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

func TestSecondLaunchShowsTheWindow(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	lock, err := acquireInstanceLock()
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	// Launched again while the first instance is still starting.
	if !notifyExistingInstance() {
		t.Fatal("the running instance was not found")
	}
	shown := make(chan struct{}, 2)
	testutil.WaitFor(t, 5*time.Second, "request remembered", func() bool {
		lock.mu.Lock()
		defer lock.mu.Unlock()
		return lock.pending
	})
	lock.OnActivate(func() { shown <- struct{}{} })
	<-shown
	if !notifyExistingInstance() {
		t.Fatal("the running instance was not found")
	}
	select {
	case <-shown:
	case <-time.After(5 * time.Second):
		t.Fatal("the window was not shown")
	}
}
