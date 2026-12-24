package tray

import (
	"image"
	"outlookgo/internal/testutil"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// fakePanel is a desktop panel that accepts tray icons.
type fakePanel struct {
	mu    sync.Mutex
	items []string
}

func (p *fakePanel) RegisterStatusNotifierItem(service string) *dbus.Error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.items = append(p.items, service)
	return nil
}

func (p *fakePanel) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.items)
}

func TestIconFollowsThePanel(t *testing.T) {
	testutil.PrivateBus(t)
	tr, err := New("Test", image.NewRGBA(image.Rect(0, 0, 256, 256)), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Stop()
	var mu sync.Mutex
	var states []bool
	tr.OnVisible(func(v bool) {
		mu.Lock()
		defer mu.Unlock()
		states = append(states, v)
	})
	last := func() (n int, v bool) {
		mu.Lock()
		defer mu.Unlock()
		if n = len(states); n > 0 {
			v = states[n-1]
		}
		return n, v
	}
	// At login the application may start before the panel.
	if err := tr.Start(); err != nil {
		t.Fatalf("starting without a panel: %v", err)
	}
	if _, visible := last(); visible {
		t.Error("the icon counts as visible without a panel")
	}
	for round := range 2 { // the second round is a restarted panel
		panel := &fakePanel{}
		_, stop := testutil.BusService(t, watcherName, watcherPath, watcherName, panel)
		testutil.WaitFor(t, 5*time.Second, "icon registered with the panel", func() bool {
			_, visible := last()
			return panel.count() == 1 && visible
		})
		stop()
		testutil.WaitFor(t, 5*time.Second, "loss of the panel noticed", func() bool { _, visible := last(); return !visible })
		_ = round
	}
}

func TestIconsAreSmall(t *testing.T) {
	total := 0
	for _, p := range iconPixmaps(image.NewRGBA(image.Rect(0, 0, 256, 256))) {
		if int(p.Width)*int(p.Height)*4 != len(p.Data) || p.Width > 64 {
			t.Errorf("pixmap %dx%d with %d bytes", p.Width, p.Height, len(p.Data))
		}
		total += len(p.Data)
	}
	if total == 0 || total > 32<<10 {
		t.Errorf("icons take %d bytes, want at most 32 KB", total)
	}
}

func TestGroupedMenuEventsAreHandled(t *testing.T) {
	clicked := make(chan int32, 1)
	obj := &menuObject{t: &Tray{items: []MenuItem{{ID: 5, Label: "Quit", Enabled: true, OnClick: func() { clicked <- 5 }}}}}
	missing, err := obj.EventGroup([]menuEvent{{ID: 5, EventID: "clicked"}, {ID: 77, EventID: "clicked"}})
	if err != nil || len(missing) != 1 || missing[0] != 77 {
		t.Errorf("unknown items = %v, %v", missing, err)
	}
	select {
	case <-clicked:
	case <-time.After(2 * time.Second):
		t.Fatal("a click sent as an event group is ignored")
	}
}
