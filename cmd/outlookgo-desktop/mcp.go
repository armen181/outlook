package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"sync"
	"time"

	"outlookgo/internal/config"
	"outlookgo/internal/server"
)

// mcpListener serves only the MCP endpoint (AI access) on a loopback port.
// Nothing is exposed while the setting is off.
type mcpListener struct {
	srv *server.Server

	mu     sync.Mutex
	http   *http.Server
	served config.MCPSettings
}

// apply opens, moves or closes the port to match the settings.
func (l *mcpListener) apply(want config.MCPSettings) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.http != nil && want.Enabled && want.Port == l.served.Port {
		return
	}
	l.close()
	if !want.Enabled {
		return
	}
	// The fixed port keeps the address valid that agents were configured with.
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", want.Port))
	if err != nil {
		log.Printf("mcp: port %d is not available, using another one: %v", want.Port, err)
		if ln, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			log.Printf("mcp: cannot listen: %v", err)
			return
		}
	}
	addr := ln.Addr().String()
	srv := &http.Server{Handler: l.srv.MCPHandler(), ReadHeaderTimeout: 10 * time.Second}
	l.http, l.served = srv, want
	l.srv.SetMCPAddr(addr)
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("mcp listener stopped: %v", err)
		}
	}()
	log.Printf("mcp: AI access enabled, endpoint http://%s/mcp", addr)
}

func (l *mcpListener) stop() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.close()
}

func (l *mcpListener) close() {
	if l.http == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := l.http.Shutdown(ctx); err != nil {
		_ = l.http.Close() // a client that keeps its connection open
	}
	l.http = nil
	l.srv.SetMCPAddr("")
}
