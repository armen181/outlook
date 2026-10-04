// Package notify sends desktop notifications over D-Bus
// (org.freedesktop.Notifications) and plays notification sounds.
package notify

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"
	"sync"

	"github.com/godbus/dbus/v5"
)

const (
	busName   = "org.freedesktop.Notifications"
	busPath   = dbus.ObjectPath("/org/freedesktop/Notifications")
	busIface  = "org.freedesktop.Notifications"
	actionKey = "default"
)

// Notifier sends desktop notifications and reports action clicks.
type Notifier struct {
	conn     *dbus.Conn
	appName  string
	iconName string

	mu       sync.Mutex
	onAction func(id uint32, key string)

	closeOnce sync.Once
}

// New connects to the session bus and prepares the notifier.
func New(appName, iconName string) (*Notifier, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, fmt.Errorf("notify: session bus unavailable: %w", err)
	}
	n := &Notifier{conn: conn, appName: appName, iconName: iconName}
	return n, nil
}

// OnAction registers the callback invoked when a notification is clicked.
func (n *Notifier) OnAction(fn func(id uint32, key string)) {
	n.mu.Lock()
	n.onAction = fn
	n.mu.Unlock()
}

// Notify shows a notification. timeoutMS <= 0 uses the daemon default.
func (n *Notifier) Notify(title, body string, timeoutMS int) (uint32, error) {
	hints := map[string]dbus.Variant{
		"category":      dbus.MakeVariant("email"),
		"desktop-entry": dbus.MakeVariant("outlookgo"),
	}
	actions := []string{actionKey, "Open"}

	var id uint32
	call := n.conn.Object(busName, busPath).Call(busIface+".Notify", 0,
		n.appName,        // app_name
		uint32(0),        // replaces_id
		n.iconName,       // app_icon
		title,            // summary
		body,             // body
		actions,          // actions
		hints,            // hints
		int32(timeoutMS), // expire_timeout
	)
	if call.Err != nil {
		return 0, fmt.Errorf("notify: %w", call.Err)
	}
	if err := call.Store(&id); err != nil {
		return 0, err
	}
	return id, nil
}

// Listen processes ActionInvoked signals until Stop is called.
func (n *Notifier) Listen() error {
	if err := n.conn.AddMatchSignal(
		dbus.WithMatchObjectPath(busPath),
		dbus.WithMatchInterface(busIface),
		dbus.WithMatchMember("ActionInvoked"),
	); err != nil {
		return err
	}
	ch := make(chan *dbus.Signal, 16)
	n.conn.Signal(ch)
	go func() {
		for sig := range ch {
			if sig.Name != busIface+".ActionInvoked" || len(sig.Body) < 2 {
				continue
			}
			id, _ := sig.Body[0].(uint32)
			key, _ := sig.Body[1].(string)
			n.mu.Lock()
			fn := n.onAction
			n.mu.Unlock()
			if fn != nil {
				fn(id, key)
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
	log.Printf("sound: playing notification sound via %s", strings.Join(cmd.Args, " "))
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
