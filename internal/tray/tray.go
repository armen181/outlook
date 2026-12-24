// Package tray implements a freedesktop StatusNotifierItem system-tray icon
// over D-Bus (supported by KDE Plasma, GNOME with the AppIndicator extension,
// and most other desktops). It is pure Go — no cgo, no GTK.
package tray

import (
	"context"
	"fmt"
	"image"
	"os"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/prop"
)

const (
	sniPath      = dbus.ObjectPath("/StatusNotifierItem")
	menuPath     = dbus.ObjectPath("/MenuBar")
	sniInterface = "org.kde.StatusNotifierItem"
	menuIface    = "com.canonical.dbusmenu"
	watcherName  = "org.kde.StatusNotifierWatcher"
	watcherPath  = dbus.ObjectPath("/StatusNotifierWatcher")
)

// MenuItem is one entry in the tray context menu.
type MenuItem struct {
	ID        int32
	Label     string
	Separator bool
	Enabled   bool
	OnClick   func()
}

// Pixmap is the ARGB32 image format used by StatusNotifierItem.
type Pixmap struct {
	Width  int32
	Height int32
	Data   []byte
}

// ToolTip mirrors the SNI tooltip structure (sa(iiay)ss).
type ToolTip struct {
	IconName string
	Pixmaps  []Pixmap
	Title    string
	Subtitle string
}

// Tray is a connected system-tray icon.
type Tray struct {
	conn    *dbus.Conn
	busName string
	title   string
	pixmaps []Pixmap
	items   []MenuItem

	mu       sync.Mutex
	revision uint32

	onActivate func()
	onVisible  func(bool)

	closed bool
}

// New connects to the session bus and prepares the tray icon. Call Start to
// publish it.
func New(title string, icon image.Image, items []MenuItem, onActivate func()) (*Tray, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, fmt.Errorf("tray: session bus unavailable: %w", err)
	}
	t := &Tray{
		conn:       conn,
		busName:    fmt.Sprintf("org.kde.StatusNotifierItem-%d-1", os.Getpid()),
		title:      title,
		pixmaps:    iconPixmaps(icon),
		items:      items,
		onActivate: onActivate,
		revision:   1,
	}
	if t.onActivate == nil {
		t.onActivate = func() {}
	}
	return t, nil
}

// OnVisible registers a callback that reports whether a panel shows the icon.
// Call it before Start.
func (t *Tray) OnVisible(fn func(visible bool)) { t.onVisible = fn }

// Start publishes the icon. The panel may start later than the application or
// be restarted; the icon is registered whenever one appears.
func (t *Tray) Start() error {
	reply, err := t.conn.RequestName(t.busName, dbus.NameFlagDoNotQueue)
	if err != nil {
		return fmt.Errorf("tray: request name: %w", err)
	}
	if reply != dbus.RequestNameReplyPrimaryOwner {
		return fmt.Errorf("tray: name %s already taken", t.busName)
	}

	// StatusNotifierItem object.
	sni := &sniObject{t: t}
	if err := t.conn.Export(sni, sniPath, sniInterface); err != nil {
		return fmt.Errorf("tray: export item: %w", err)
	}
	spec := map[string]map[string]*prop.Prop{
		sniInterface: {
			"Category":   {Value: "ApplicationStatus", Writable: false, Emit: prop.EmitFalse},
			"Id":         {Value: "outlookgo", Writable: false, Emit: prop.EmitFalse},
			"Title":      {Value: t.title, Writable: false, Emit: prop.EmitFalse},
			"Status":     {Value: "Active", Writable: false, Emit: prop.EmitFalse},
			"IconName":   {Value: "", Writable: false, Emit: prop.EmitFalse},
			"IconPixmap": {Value: t.pixmaps, Writable: false, Emit: prop.EmitFalse},
			"ItemIsMenu": {Value: false, Writable: false, Emit: prop.EmitFalse},
			"Menu":       {Value: menuPath, Writable: false, Emit: prop.EmitFalse},
			"ToolTip":    {Value: ToolTip{Pixmaps: t.pixmaps, Title: t.title, Subtitle: "Mail & Calendar"}, Writable: false, Emit: prop.EmitFalse},
		},
	}
	if _, err := prop.Export(t.conn, sniPath, spec); err != nil {
		return fmt.Errorf("tray: export properties: %w", err)
	}

	// Context menu object.
	if err := t.conn.Export(&menuObject{t: t}, menuPath, menuIface); err != nil {
		return fmt.Errorf("tray: export menu: %w", err)
	}
	menuSpec := map[string]map[string]*prop.Prop{
		menuIface: {
			"Version":       {Value: uint32(3), Writable: false, Emit: prop.EmitFalse},
			"Status":        {Value: "normal", Writable: false, Emit: prop.EmitFalse},
			"TextDirection": {Value: "ltr", Writable: false, Emit: prop.EmitFalse},
		},
	}
	if _, err := prop.Export(t.conn, menuPath, menuSpec); err != nil {
		return fmt.Errorf("tray: export menu properties: %w", err)
	}

	return t.followPanel()
}

// followPanel registers the icon with the panel that is running and with every
// one that appears later.
func (t *Tray) followPanel() error {
	if err := t.conn.AddMatchSignal(
		dbus.WithMatchInterface("org.freedesktop.DBus"),
		dbus.WithMatchMember("NameOwnerChanged"),
		dbus.WithMatchArg(0, watcherName),
	); err != nil {
		return fmt.Errorf("tray: watch for a panel: %w", err)
	}
	ch := make(chan *dbus.Signal, 8)
	t.conn.Signal(ch)
	t.register()
	go func() {
		for sig := range ch {
			if sig.Name != "org.freedesktop.DBus.NameOwnerChanged" || len(sig.Body) != 3 || sig.Body[0] != watcherName {
				continue
			}
			if owner, _ := sig.Body[2].(string); owner != "" {
				t.register()
			} else {
				t.visible(false)
			}
		}
	}()
	return nil
}

func (t *Tray) register() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	call := t.conn.Object(watcherName, watcherPath).CallWithContext(ctx, watcherName+".RegisterStatusNotifierItem", 0, t.busName)
	t.visible(call.Err == nil)
}

func (t *Tray) visible(v bool) {
	if t.onVisible != nil {
		t.onVisible(v)
	}
}

// Stop removes the tray icon.
func (t *Tray) Stop() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return
	}
	t.closed = true
	_, _ = t.conn.ReleaseName(t.busName)
	_ = t.conn.Close()
}

// SetMenu replaces the context menu entries.
func (t *Tray) SetMenu(items []MenuItem) {
	t.mu.Lock()
	t.items = items
	t.revision++
	t.mu.Unlock()
}

// --- StatusNotifierItem methods ---

type sniObject struct{ t *Tray }

func (o *sniObject) Activate(x, y int32) *dbus.Error {
	go o.t.onActivate()
	return nil
}

func (o *sniObject) SecondaryActivate(x, y int32) *dbus.Error { return nil }

func (o *sniObject) ContextMenu(x, y int32) *dbus.Error { return nil }

func (o *sniObject) Scroll(delta int32, orientation string) *dbus.Error { return nil }

// --- com.canonical.dbusmenu ---

func (o *menuObject) Event(id int32, eventID string, _ dbus.Variant, _ uint32) *dbus.Error {
	o.handle(id, eventID)
	return nil
}

// handle runs the action of a clicked item and reports whether the item exists.
func (o *menuObject) handle(id int32, eventID string) bool {
	o.t.mu.Lock()
	defer o.t.mu.Unlock()
	for _, item := range o.t.items {
		if item.ID != id {
			continue
		}
		if eventID == "clicked" && item.Enabled && item.OnClick != nil {
			go item.OnClick()
		}
		return true
	}
	return id == 0 // the menu itself
}

type menuEvent struct {
	ID        int32
	EventID   string
	Data      dbus.Variant
	Timestamp uint32
}

// EventGroup is how some panels deliver clicks. It returns the unknown items.
func (o *menuObject) EventGroup(events []menuEvent) ([]int32, *dbus.Error) {
	missing := []int32{}
	for _, e := range events {
		if !o.handle(e.ID, e.EventID) {
			missing = append(missing, e.ID)
		}
	}
	return missing, nil
}

func (o *menuObject) AboutToShow(id int32) (bool, *dbus.Error) { return false, nil }

func (o *menuObject) AboutToShowGroup(ids []int32) ([]int32, []int32, *dbus.Error) {
	return nil, nil, nil
}

// --- introspection (helps some hosts) ---

// IntrospectXML is a minimal introspection document for the menu object.
const IntrospectXML = `<node>
  <interface name="com.canonical.dbusmenu">
    <method name="GetLayout">
      <arg type="i" direction="in"/>
      <arg type="i" direction="in"/>
      <arg type="as" direction="in"/>
      <arg type="u" direction="out"/>
      <arg type="(ia{sv}av)" direction="out"/>
    </method>
    <method name="Event">
      <arg type="i" direction="in"/>
      <arg type="s" direction="in"/>
      <arg type="v" direction="in"/>
      <arg type="u" direction="in"/>
    </method>
    <property name="Version" type="u" access="read"/>
    <property name="Status" type="s" access="read"/>
  </interface>
</node>`
