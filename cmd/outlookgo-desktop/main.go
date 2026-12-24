// Command outlookgo-desktop is the native Linux desktop shell for outlookgo:
// a real application window (WebKitGTK, no browser chrome), a system-tray icon
// with desktop notifications, and a desktop-launcher entry.
package main

import (
	"context"
	_ "embed"
	"flag"
	"fmt"
	"log"
	"net/url"
	"os"
	"os/signal"
	"syscall"

	"outlookgo/internal/config"
	"outlookgo/internal/server"
	"outlookgo/internal/webview"
)

//go:embed icon.png
var iconPNG []byte

const (
	appName = "Outlook Go"
	// appURL is where the window loads the embedded UI from. The page's
	// fetch("/api/…") calls go to the same scheme and are answered in-process:
	// no TCP socket is opened for the GUI at all.
	appURL = "outlookgo://app"
)

// version is the application version (set with -ldflags).
var version = "0.1.0"

func main() {
	noTray := flag.Bool("no-tray", false, "do not create a system-tray icon")
	noNotify := flag.Bool("no-notify", false, "do not show desktop notifications")
	noSound := flag.Bool("no-sound", false, "do not play notification sounds")
	debugUI := flag.Bool("debug", false, "enable web inspector")
	install := flag.Bool("install", false, "install the desktop entry and icon, then exit")
	flag.Parse()

	if *install {
		if err := installDesktopEntry(); err != nil {
			log.Fatalf("install: %v", err)
		}
		return
	}

	// Single instance: a second launch just asks the running app to show itself.
	if notifyExistingInstance() {
		fmt.Println(appName + " is already running — bringing up the window")
		return
	}
	lock, err := acquireInstanceLock()
	if err != nil {
		log.Fatalf("cannot start: %v", err)
	}
	defer lock.Close()

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	settings := cfg.EffectiveSettings()

	server.Version = version
	srv := server.New(cfg)
	srv.SetDownloadsDir(downloadsDir())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srv.StartBackground(ctx)

	w := webview.New(appName, 1120, 780, webview.Options{Debug: *debugUI, GPU: settings.Desktop.HardwareAcceleration})
	defer w.Destroy()
	w.SetAppOrigin(appURL)
	w.SetSchemeHandler(srv.SchemeHandler(ctx))
	window := newAppWindow(w, appURL, func() bool { return srv.Settings().Desktop.FreeMemory })
	w.OnVisibility(window.visibilityChanged)
	w.OnCrash(window.crashed)
	// Android-style sign-in: the web view itself loads the Microsoft sign-in
	// page, and its redirect back to the app (msauth://…) is intercepted here
	// and handed to the backend to complete the login.
	w.SetAuthCapture(func(redirect string) {
		log.Printf("captured sign-in redirect, completing login")
		w.LoadFromThread(appURL + "/?shell=desktop&captured=" + url.QueryEscape(redirect))
	})
	if path, err := writeIconFile(); err == nil {
		w.SetIcon(path)
	}
	lock.OnActivate(window.present)

	sh := &shell{
		srv: srv, native: w, window: window, mcp: &mcpListener{srv: srv},
		noTray: *noTray, noNotify: *noNotify, noSound: *noSound,
	}
	sh.start(ctx)

	// Graceful shutdown on Ctrl+C as well.
	sigCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	go func() {
		<-sigCtx.Done()
		w.Terminate()
	}()

	// Without a tray icon a hidden window could not be opened again.
	hidden := settings.Desktop.StartMinimized && settings.Desktop.TrayIcon && !*noTray
	w.Run(!hidden) // blocks until the window closes
	cancel()
	sh.stop()
	fmt.Println("outlookgo-desktop stopped")
}
