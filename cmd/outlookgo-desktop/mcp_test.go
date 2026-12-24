package main

import (
	"fmt"
	"net"
	"net/http"
	"testing"

	"outlookgo/internal/config"
	"outlookgo/internal/server"
)

func reachable(port int) bool {
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/mcp", port))
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return true
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func TestMCPListenerKeepsItsPort(t *testing.T) {
	t.Setenv("OUTLOOKGO_CONFIG_DIR", t.TempDir())
	l := &mcpListener{srv: server.New(&config.Config{})}
	defer l.stop()
	first, second := freePort(t), freePort(t)

	l.apply(config.MCPSettings{Enabled: false, Port: first})
	if reachable(first) {
		t.Error("the port is open although AI access is off")
	}
	l.apply(config.MCPSettings{Enabled: true, Port: first})
	if !reachable(first) {
		t.Fatal("not reachable on the configured port")
	}
	running := l.http
	l.apply(config.MCPSettings{Enabled: true, Port: first, MaxResults: 5})
	if l.http != running {
		t.Error("an unrelated change restarted the listener and dropped its clients")
	}
	l.apply(config.MCPSettings{Enabled: true, Port: second})
	if reachable(first) || !reachable(second) {
		t.Error("the listener did not move to the new port")
	}
	l.apply(config.MCPSettings{Enabled: false, Port: second})
	if reachable(second) {
		t.Error("still reachable after switching off")
	}

	// Another program uses the port: AI access still works, on another one.
	busy, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", first))
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	if l.apply(config.MCPSettings{Enabled: true, Port: first}); l.http == nil {
		t.Error("no fallback for a busy port")
	}
}
