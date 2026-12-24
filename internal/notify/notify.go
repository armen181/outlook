// Package notify sends desktop notifications over D-Bus
// (org.freedesktop.Notifications) and plays notification sounds.
package notify

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	busName   = "org.freedesktop.Notifications"
	busPath   = dbus.ObjectPath("/org/freedesktop/Notifications")
	busIface  = "org.freedesktop.Notifications"
	actionKey = "default"
)

// callTimeout limits waiting for the notification service.
var callTimeout = 5 * time.Second

// Notifier sends desktop notifications and reports clicks on them.
type Notifier struct {
	conn     *dbus.Conn
	appName  string
	iconName string

	mu     sync.Mutex
	clicks map[uint32]func() // per visible notification
	markup *bool             // whether the service interprets HTML-like tags

	closeOnce sync.Once
}

// New connects to the session bus and prepares the notifier.
func New(appName, iconName string) (*Notifier, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, fmt.Errorf("notify: session bus unavailable: %w", err)
	}
	n := &Notifier{conn: conn, appName: appName, iconName: iconName, clicks: map[uint32]func(){}}
	if err := n.listen(); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("notify: %w", err)
	}
	return n, nil
}

// Notify shows a notification and calls onClick (may be nil) when the user
// clicks it. timeoutMS <= 0 uses the service's default.
func (n *Notifier) Notify(title, body string, timeoutMS int, onClick func()) (uint32, error) {
	hints := map[string]dbus.Variant{
		"category":      dbus.MakeVariant("email"),
		"desktop-entry": dbus.MakeVariant("outlookgo"),
	}
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()

	// The lock makes a click wait until its notification is registered.
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.interpretsMarkup(ctx) {
		body = escapeMarkup.Replace(body)
	}
	var id uint32
	err := n.conn.Object(busName, busPath).CallWithContext(ctx, busIface+".Notify", 0,
		n.appName,                   // app_name
		uint32(0),                   // replaces_id
		n.iconName,                  // app_icon
		title,                       // summary
		body,                        // body
		[]string{actionKey, "Open"}, // actions
		hints,                       // hints
		int32(timeoutMS),            // expire_timeout
	).Store(&id)
	if err != nil {
		return 0, fmt.Errorf("notify: %w", err)
	}
	if onClick != nil {
		n.clicks[id] = onClick
	}
	return id, nil
}

// escapeMarkup keeps text from mail from being shown as formatting or links.
var escapeMarkup = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

func (n *Notifier) interpretsMarkup(ctx context.Context) bool {
	if n.markup == nil {
		var caps []string
		if err := n.conn.Object(busName, busPath).CallWithContext(ctx, busIface+".GetCapabilities", 0).Store(&caps); err != nil {
			return true // ask again next time
		}
		found := slices.Contains(caps, "body-markup")
		n.markup = &found
	}
	return *n.markup
}

// listen follows clicks and closed notifications until Stop is called. The
// signals are broadcast: they also report other applications' notifications.
func (n *Notifier) listen() error {
	for _, member := range []string{"ActionInvoked", "NotificationClosed"} {
		if err := n.conn.AddMatchSignal(
			dbus.WithMatchObjectPath(busPath),
			dbus.WithMatchInterface(busIface),
			dbus.WithMatchMember(member),
		); err != nil {
			return err
		}
	}
	ch := make(chan *dbus.Signal, 16)
	n.conn.Signal(ch)
	go func() {
		for sig := range ch {
			if len(sig.Body) < 2 {
				continue
			}
			id, _ := sig.Body[0].(uint32)
			n.mu.Lock()
			fn := n.clicks[id]
			delete(n.clicks, id)
			n.mu.Unlock()
			if key, _ := sig.Body[1].(string); fn != nil && key == actionKey && sig.Name == busIface+".ActionInvoked" {
				fn()
			}
		}
	}()
	return nil
}

// Stop closes the bus connection.
func (n *Notifier) Stop() {
	n.closeOnce.Do(func() {
		_ = n.conn.Close()
	})
}

// --- sound ---

// soundCandidates are the freedesktop theme sound names we try in order.
var soundCandidates = []string{
	"/usr/share/sounds/freedesktop/stereo/message-new-instant.oga",
	"/usr/share/sounds/freedesktop/stereo/message.oga",
	"/usr/share/sounds/freedesktop/stereo/bell.oga",
	"/usr/share/sounds/freedesktop/stereo/complete.oga",
}

// PlaySound plays the notification sound, preferring the user's custom file.
// It never blocks: playback runs detached.
func PlaySound(customPath string) {
	cmd := soundCommand(customPath, exec.LookPath, fileExists)
	if cmd == nil {
		return
	}
	if err := cmd.Start(); err != nil {
		log.Printf("sound: %v", err)
		return
	}
	go func() { _ = cmd.Wait() }()
}

// soundCommand selects a player command; separated for testing.
func soundCommand(customPath string, lookPath func(string) (string, error), exists func(string) bool) *exec.Cmd {
	// Custom file first (any player that can handle it).
	if customPath != "" && exists(customPath) {
		if p, err := lookPath("paplay"); err == nil {
			return exec.Command(p, customPath)
		}
		if p, err := lookPath("ffplay"); err == nil {
			return exec.Command(p, "-nodisp", "-autoexit", "-loglevel", "quiet", customPath)
		}
		if p, err := lookPath("aplay"); err == nil {
			return exec.Command(p, "-q", customPath)
		}
	}
	// Desktop sound theme event (KDE/GNOME play the configured system sound).
	if p, err := lookPath("canberra-gtk-play"); err == nil {
		return exec.Command(p, "-i", "message-new-instant")
	}
	// Fall back to a known theme file.
	for _, file := range soundCandidates {
		if !exists(file) {
			continue
		}
		if p, err := lookPath("paplay"); err == nil {
			return exec.Command(p, file)
		}
		if p, err := lookPath("ffplay"); err == nil {
			return exec.Command(p, "-nodisp", "-autoexit", "-loglevel", "quiet", file)
		}
	}
	return nil
}

func fileExists(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir()
}
