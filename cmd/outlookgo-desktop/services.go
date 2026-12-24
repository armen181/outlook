package main

import (
	"bytes"
	"context"
	"image/png"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"outlookgo/internal/config"
	"outlookgo/internal/notify"
	"outlookgo/internal/server"
	"outlookgo/internal/tray"
	"outlookgo/internal/webview"
)

// shell connects the desktop integration (tray, notifications, AI access) to
// the window and keeps it in line with the settings while the app runs.
type shell struct {
	srv     *server.Server
	native  *webview.WebView
	window  *appWindow
	watcher *mailWatcher
	mcp     *mcpListener

	noTray   bool // command-line switches
	noNotify bool
	noSound  bool

	mu          sync.Mutex
	tray        *tray.Tray
	trayVisible bool
	closeToTray bool
	notifier    *notify.Notifier
}

// start runs everything the settings ask for.
func (s *shell) start(ctx context.Context) {
	s.watcher = newMailWatcher(watcherDeps{
		settings:    s.srv.Settings,
		accounts:    s.srv.AccountRefs,
		get:         s.srv.InternalGet,
		show:        s.notify,
		sound:       s.sound,
		openMessage: s.window.openMessage,
		openEvent:   s.window.openEvent,
		now:         time.Now,
	})
	s.srv.OnSettingsChange(func(_, now config.Settings) {
		s.apply(now)
		s.watcher.poke(false)
	})
	s.apply(s.srv.Settings())
	if !s.noNotify {
		go s.watcher.run(ctx)
	}
}

// apply brings tray, closing behaviour and AI access in line with the settings.
func (s *shell) apply(now config.Settings) {
	s.mcp.apply(now.MCP)
	s.mu.Lock()
	s.closeToTray = now.Desktop.CloseToTray
	want, have := now.Desktop.TrayIcon && !s.noTray, s.tray != nil
	old := s.tray
	if !want {
		s.tray, s.trayVisible = nil, false
	}
	s.mu.Unlock()
	switch {
	case want && !have:
		s.startTray()
	case !want && have:
		old.Stop()
	}
	s.updateClosing()
}

// updateClosing lets the window hide only while a tray icon can bring it back.
func (s *shell) updateClosing() {
	s.mu.Lock()
	hide := s.closeToTray && s.trayVisible
	s.mu.Unlock()
	s.native.Dispatch(func() { s.native.SetCloseToTray(hide) })
}

func (s *shell) startTray() {
	icon, err := png.Decode(bytes.NewReader(iconPNG))
	if err != nil {
		log.Printf("tray: bad icon: %v", err)
		return
	}
	items := []tray.MenuItem{
		{ID: 1, Label: "Open " + appName, Enabled: true, OnClick: s.window.present},
		{ID: 2, Label: "Sync now", Enabled: true, OnClick: s.syncNow},
		{ID: 3, Label: "Settings…", Enabled: true, OnClick: s.window.openSettings},
		{ID: 4, Separator: true},
		{ID: 5, Label: "Quit", Enabled: true, OnClick: s.native.Terminate},
	}
	t, err := tray.New(appName, icon, items, s.window.present)
	if err != nil {
		log.Printf("tray unavailable: %v", err)
		return
	}
	s.mu.Lock()
	s.tray = t
	s.mu.Unlock()
	t.OnVisible(func(visible bool) {
		s.mu.Lock()
		if s.tray == t {
			s.trayVisible = visible
		}
		s.mu.Unlock()
		s.updateClosing()
	})
	if err := t.Start(); err != nil {
		log.Printf("tray unavailable: %v", err)
		t.Stop()
		s.mu.Lock()
		s.tray, s.trayVisible = nil, false
		s.mu.Unlock()
	}
}

// notify shows a notification, connecting to the desktop when first needed.
func (s *shell) notify(title, body string, onClick func()) {
	s.mu.Lock()
	if s.notifier == nil {
		n, err := notify.New(appName, "outlookgo")
		if err != nil {
			s.mu.Unlock()
			log.Printf("notifications unavailable: %v", err)
			return
		}
		s.notifier = n
	}
	n := s.notifier
	s.mu.Unlock()
	if _, err := n.Notify(title, body, 8000, onClick); err != nil {
		log.Printf("%v", err)
	}
}

func (s *shell) sound(file string) {
	if !s.noSound {
		notify.PlaySound(file)
	}
}

// syncNow fetches calendars and mail of all accounts and updates the window.
func (s *shell) syncNow() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	accounts, hasCalendar := s.srv.AccountRefs()
	for _, acct := range accounts {
		if !hasCalendar[acct] {
			continue
		}
		if err := s.srv.InternalPost(ctx, "/api/calendar/sync?account="+url.QueryEscape(acct), nil, nil); err != nil {
			log.Printf("sync: %v", err)
			s.notify("Sync failed", "Could not update "+acct+". Open Outlook Go for details.", s.window.present)
		}
	}
	s.watcher.poke(true)
	s.window.refresh()
}

func (s *shell) stop() {
	s.mcp.stop()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tray != nil {
		s.tray.Stop()
	}
	if s.notifier != nil {
		s.notifier.Stop()
	}
}

// writeIconFile extracts the embedded icon for the GTK window.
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

// downloadsDir is where attachments are saved.
func downloadsDir() string {
	if dir := webview.DownloadsDir(); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Downloads")
}
