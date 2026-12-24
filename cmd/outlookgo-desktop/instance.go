package main

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// instanceLock is a single-instance guard backed by a unix socket. A second
// launch connects to the socket and asks the running instance to show itself.
type instanceLock struct {
	path string
	ln   net.Listener

	mu       sync.Mutex
	activate func()
	pending  bool // asked to show before the window existed
}

func lockPath() string {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "outlookgo-desktop.sock")
}

// acquireInstanceLock returns an error when another instance is already running.
func acquireInstanceLock() (*instanceLock, error) {
	path := lockPath()
	ln, err := net.Listen("unix", path)
	if err != nil {
		// The socket file may be left over from a crashed instance: if nobody
		// is listening on it, it is stale and can be reclaimed.
		if conn, dialErr := net.DialTimeout("unix", path, 500*time.Millisecond); dialErr == nil {
			conn.Close()
			return nil, fmt.Errorf("another instance holds %s", path)
		}
		if rmErr := os.Remove(path); rmErr != nil {
			return nil, fmt.Errorf("another instance holds %s", path)
		}
		ln, err = net.Listen("unix", path)
		if err != nil {
			return nil, fmt.Errorf("another instance holds %s", path)
		}
	}
	l := &instanceLock{path: path, ln: ln}
	go l.serve()
	return l, nil
}

func (l *instanceLock) Close() {
	_ = l.ln.Close()
	_ = os.Remove(l.path)
}

// serve answers "show" requests from secondary launches.
func (l *instanceLock) serve() {
	for {
		conn, err := l.ln.Accept()
		if err != nil {
			return
		}
		go func(c net.Conn) {
			defer c.Close()
			_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
			line, _ := bufio.NewReader(c).ReadString('\n')
			if strings.TrimSpace(line) == "show" {
				l.show()
			}
		}(conn)
	}
}

func (l *instanceLock) show() {
	l.mu.Lock()
	fn := l.activate
	l.pending = fn == nil
	l.mu.Unlock()
	if fn != nil {
		fn()
	}
}

// OnActivate sets what presents the window when the app is launched again.
func (l *instanceLock) OnActivate(fn func()) {
	l.mu.Lock()
	l.activate = fn
	pending := l.pending
	l.pending = false
	l.mu.Unlock()
	if pending {
		fn()
	}
}

// notifyExistingInstance tells a running instance to show its window.
func notifyExistingInstance() bool {
	conn, err := net.DialTimeout("unix", lockPath(), 500*time.Millisecond)
	if err != nil {
		return false
	}
	defer conn.Close()
	_, _ = conn.Write([]byte("show\n"))
	return true
}
