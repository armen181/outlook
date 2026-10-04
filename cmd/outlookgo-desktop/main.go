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

const appName = "Outlook Go"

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
	log.Printf("settings: tray=%v closeToTray=%v startMinimized=%v notifications=%v mail=%v calendar=%v sound=%v poll=%ds",
		settings.Desktop.TrayIcon, settings.Desktop.CloseToTray, settings.Desktop.StartMinimized,
		settings.Notifications.Desktop, settings.Notifications.Mail, settings.Notifications.Calendar,
		settings.Notifications.Sound, settings.Notifications.PollSeconds)

	server.Version = "0.4.0"
	srv := server.New(cfg)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// The window loads the app UI straight from the embedded assets over the
	// outlookgo:// scheme; the page's fetch("/api/…") calls are answered by the
	// backend in-process. No TCP socket is opened for the GUI at all.
	appURL := "outlookgo://app"

	// AI access (MCP) is the only part that needs a socket, and only while the
	// user has it enabled: it serves nothing but /mcp, behind a bearer token.
	stopMCP := startMCPListener(ctx, srv, cfg)
	defer stopMCP()
	srv.SetMCPToggle(func(enabled bool) {
		stopMCP()
		if enabled {
			stopMCP = startMCPListener(ctx, srv, cfg)
		} else {
			srv.SetMCPAddr("")
		}
	})

	w := webview.New(appName, 1120, 780, *debugUI)
	defer w.Destroy()
	w.SetAppOrigin(appURL)
	w.SetSchemeHandler(srv.SchemeHandler(ctx))
	// Android-style sign-in: the web view itself loads the Microsoft sign-in
	// page, and its redirect back to the app (msauth://…) is intercepted here
	// and handed to the backend to complete the login.
	w.SetAuthCapture(func(redirect string) {
		log.Printf("captured sign-in redirect, completing login")
		w.LoadFromThread(appURL + "/?shell=desktop&captured=" + url.QueryEscape(redirect))
	})
	w.SetCloseToTray(settings.Desktop.CloseToTray)
	if path, err := writeIconFile(); err == nil {
		w.SetIcon(path)
	}
	w.Navigate(appURL + "/?shell=desktop")

	activateHook = func() { w.Present() }

	// Desktop notifications (new mail + calendar reminders).
	if !*noNotify && settings.Notifications.Desktop {
		startNotifications(ctx, srv, w, *noSound)
	}

	if !*noTray && settings.Desktop.TrayIcon {
		startTray(ctx, srv, appURL, w)
	}

	// Graceful shutdown on Ctrl+C as well.
	sigCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	go func() {
		<-sigCtx.Done()
		w.Terminate()
	}()

	w.Run(!settings.Desktop.StartMinimized) // blocks until the window closes
	cancel()
	stopTray()
	stopNotifications()
	fmt.Println("outlookgo-desktop stopped")
}

// --- notifications ---

// --- system tray ---

// --- helpers ---
