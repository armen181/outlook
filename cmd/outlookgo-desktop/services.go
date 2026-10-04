package main

import (
	"bytes"
	"context"
	"image/png"
	"log"
	"net"
	"net/http"
	"os"
	"outlookgo/internal/config"
	"outlookgo/internal/notify"
	"outlookgo/internal/server"
	"outlookgo/internal/tray"
	"outlookgo/internal/webview"
	"path/filepath"
	"time"
)

var activeNotifier *notify.Notifier

func startNotifications(ctx context.Context, srv *server.Server, w *webview.WebView, forceNoSound bool) {
	n, err := notify.New(appName, "mail-unread")
	if err != nil {
		log.Printf("notifications unavailable: %v", err)
		return
	}
	n.OnAction(func(id uint32, key string) {
		if key == "default" {
			w.Present()
		}
	})
	if err := n.Listen(); err != nil {
		log.Printf("notification listener unavailable: %v", err)
	}
	activeNotifier = n

	watcher := newMailWatcher(srv, n, forceNoSound)
	go watcher.run(ctx)
}

func stopNotifications() {
	if activeNotifier != nil {
		activeNotifier.Stop()
		activeNotifier = nil
	}
}

var activeTray *tray.Tray

func startTray(ctx context.Context, srv *server.Server, appURL string, w *webview.WebView) {
	icon, err := png.Decode(bytes.NewReader(iconPNG))
	if err != nil {
		log.Printf("tray: bad icon: %v", err)
		return
	}

	items := []tray.MenuItem{
		{ID: 1, Label: "Open " + appName, Enabled: true, OnClick: func() { w.Present() }},
		{ID: 2, Label: "Sync now", Enabled: true, OnClick: func() { syncNow(srv) }},
		{ID: 3, Label: "Settings…", Enabled: true, OnClick: func() {
			w.LoadFromThread(appURL + "/?shell=desktop&settings=1")
			w.Present()
		}},
		{ID: 4, Separator: true},
		{ID: 5, Label: "Quit", Enabled: true, OnClick: func() { w.Terminate() }},
	}

	t, err := tray.New(appName, icon, items, func() { w.Present() })
	if err != nil {
		log.Printf("tray unavailable: %v", err)
		return
	}
	if err := t.Start(); err != nil {
		log.Printf("tray unavailable: %v", err)
		t.Stop()
		return
	}
	activeTray = t
	_ = ctx // tray lifetime is tied to the process
}

func stopTray() {
	if activeTray != nil {
		activeTray.Stop()
		activeTray = nil
	}
}

// syncNow triggers a calendar sync for the default Graph account.
func syncNow(srv *server.Server) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	err := srv.InternalPost(ctx, "/api/calendar/sync", nil, nil)
	if err != nil {
		log.Printf("sync: %v", err)
		return
	}
}

// writeIconFile extracts the embedded icon for the GTK window and tray.
func writeIconFile() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir = filepath.Join(dir, "outlookgo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "icon.png")
	if err := os.WriteFile(path, iconPNG, 0o644); err != nil {
		return "", err
	}
	return path, nil
}

// startMCPListener opens a loopback port that serves only the MCP endpoint
// (AI access). Nothing is exposed while the setting is off.
func startMCPListener(ctx context.Context, srv *server.Server, cfg *config.Config) func() {
	if !cfg.EffectiveSettings().MCP.Enabled {
		return func() {}
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Printf("mcp: cannot listen: %v", err)
		return func() {}
	}
	srv.SetMCPAddr(ln.Addr().String())
	httpSrv := &http.Server{Handler: srv.MCPHandler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := httpSrv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("mcp listener stopped: %v", err)
		}
	}()
	log.Printf("mcp: AI access enabled, endpoint http://%s/mcp", ln.Addr().String())
	return func() {
		shutdownCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdownCtx)
	}
}
