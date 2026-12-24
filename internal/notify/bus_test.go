package notify

import (
	"outlookgo/internal/testutil"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// fakeDaemon is a notification service that records what it is asked to show.
type fakeDaemon struct {
	mu     sync.Mutex
	caps   []string
	bodies []string
	hang   chan struct{}
}

func (d *fakeDaemon) GetCapabilities() ([]string, *dbus.Error) { return d.caps, nil }

func (d *fakeDaemon) Notify(_ string, _ uint32, _, _, body string, _ []string, _ map[string]dbus.Variant, _ int32) (uint32, *dbus.Error) {
	if d.hang != nil {
		<-d.hang
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.bodies = append(d.bodies, body)
	return uint32(100 + len(d.bodies)), nil
}

func startDaemon(t *testing.T, d *fakeDaemon) (*Notifier, *dbus.Conn) {
	t.Helper()
	testutil.PrivateBus(t)
	conn, _ := testutil.BusService(t, busName, busPath, busIface, d)
	n, err := New("Test", "mail-unread")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(n.Stop)
	return n, conn
}

func TestClickReachesOnlyItsOwnNotification(t *testing.T) {
	n, daemon := startDaemon(t, &fakeDaemon{})
	clicks := make(chan string, 4)
	first, err := n.Notify("one", "", 1000, func() { clicks <- "one" })
	if err != nil {
		t.Fatal(err)
	}
	second, err := n.Notify("two", "", 1000, func() { clicks <- "two" })
	if err != nil {
		t.Fatal(err)
	}
	emit := func(member string, args ...any) {
		if err := daemon.Emit(busPath, busIface+"."+member, args...); err != nil {
			t.Fatal(err)
		}
	}
	emit("ActionInvoked", uint32(7), "default")  // another application's
	emit("NotificationClosed", first, uint32(1)) // expired: can no longer be clicked
	emit("ActionInvoked", first, "default")
	emit("ActionInvoked", second, "default")
	select {
	case got := <-clicks:
		if got != "two" {
			t.Errorf("clicked %q, want two", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the click was not reported")
	}
	if len(clicks) != 0 {
		t.Errorf("unexpected click %q", <-clicks)
	}
}

func TestBodyMarkupIsEscaped(t *testing.T) {
	const body = `<b>Win & <a href="http://x">click</a>`
	for name, tc := range map[string]struct {
		caps []string
		want string
	}{
		"daemon with markup": {[]string{"body", "body-markup"}, `&lt;b&gt;Win &amp; &lt;a href="http://x"&gt;click&lt;/a&gt;`},
		"plain text daemon":  {[]string{"body"}, body},
	} {
		t.Run(name, func(t *testing.T) {
			d := &fakeDaemon{caps: tc.caps}
			n, _ := startDaemon(t, d)
			if _, err := n.Notify("t", body, 1000, nil); err != nil {
				t.Fatal(err)
			}
			d.mu.Lock()
			defer d.mu.Unlock()
			if d.bodies[0] != tc.want {
				t.Errorf("body = %q, want %q", d.bodies[0], tc.want)
			}
		})
	}
}

func TestHangingDaemonDoesNotBlock(t *testing.T) {
	old := callTimeout
	callTimeout = 200 * time.Millisecond
	defer func() { callTimeout = old }()
	hang := make(chan struct{})
	n, _ := startDaemon(t, &fakeDaemon{hang: hang})
	t.Cleanup(func() { close(hang) })
	done := make(chan error, 1)
	go func() { _, err := n.Notify("t", "b", 1000, nil); done <- err }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("want an error from a daemon that never answers")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Notify blocks forever")
	}
}
