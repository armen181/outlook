package tray

import (
	"image"
	"image/color"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

func TestImageToPixmaps(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2, 1))
	img.Set(0, 0, color.RGBA{R: 0x11, G: 0x22, B: 0x33, A: 0xFF})
	img.Set(1, 0, color.RGBA{R: 0, G: 0, B: 0, A: 0})

	pixmaps := ImageToPixmaps(img)
	if len(pixmaps) != 1 {
		t.Fatalf("pixmaps = %d", len(pixmaps))
	}
	p := pixmaps[0]
	if p.Width != 2 || p.Height != 1 {
		t.Fatalf("size = %dx%d", p.Width, p.Height)
	}
	want := []byte{0xFF, 0x11, 0x22, 0x33, 0x00, 0x00, 0x00, 0x00}
	if len(p.Data) != len(want) {
		t.Fatalf("data len = %d", len(p.Data))
	}
	for i := range want {
		if p.Data[i] != want[i] {
			t.Fatalf("data = %v, want %v", p.Data, want)
		}
	}
	if ImageToPixmaps(nil) != nil {
		t.Error("nil image should yield nil pixmaps")
	}
}

func TestMenuLayout(t *testing.T) {
	tr := &Tray{
		revision: 7,
		items: []MenuItem{
			{ID: 1, Label: "Open Outlook Go", Enabled: true},
			{ID: 2, Label: "Sync now", Enabled: true},
			{ID: 3, Separator: true},
			{ID: 4, Label: "Quit", Enabled: true},
		},
	}
	obj := &menuObject{t: tr}
	rev, layout, dbusErr := obj.GetLayout(0, 1, nil)
	if dbusErr != nil {
		t.Fatalf("GetLayout error: %v", dbusErr)
	}
	if rev != 7 {
		t.Errorf("revision = %d", rev)
	}
	if len(layout.Children) != 4 {
		t.Fatalf("children = %d", len(layout.Children))
	}

	first, ok := layout.Children[0].Value().(LayoutItem)
	if !ok {
		t.Fatalf("child type = %T", layout.Children[0].Value())
	}
	if first.ID != 1 || first.Properties["label"].Value() != "Open Outlook Go" {
		t.Errorf("first = %+v", first)
	}
	if first.Properties["enabled"].Value() != true || first.Properties["type"].Value() != "standard" {
		t.Errorf("first props = %+v", first.Properties)
	}

	sep, ok := layout.Children[2].Value().(LayoutItem)
	if !ok || sep.Properties["type"].Value() != "separator" {
		t.Errorf("separator = %+v", layout.Children[2].Value())
	}
}

func TestMenuEventDispatch(t *testing.T) {
	clicked := make(chan int32, 1)
	tr := &Tray{
		revision: 1,
		items: []MenuItem{
			{ID: 1, Label: "One", Enabled: true, OnClick: func() { clicked <- 1 }},
			{ID: 2, Label: "Two", Enabled: false, OnClick: func() { clicked <- 2 }},
		},
	}
	obj := &menuObject{t: tr}

	// Clicking an enabled item fires its callback.
	if err := obj.Event(1, "clicked", dbus.MakeVariant(""), 0); err != nil {
		t.Fatal(err)
	}
	select {
	case id := <-clicked:
		if id != 1 {
			t.Fatalf("clicked id = %d", id)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("click callback not fired")
	}

	// A disabled item does not.
	_ = obj.Event(2, "clicked", dbus.MakeVariant(""), 0)
	// Unknown ids and other events are ignored.
	_ = obj.Event(99, "clicked", dbus.MakeVariant(""), 0)
	_ = obj.Event(1, "hovered", dbus.MakeVariant(""), 0)

	select {
	case id := <-clicked:
		t.Fatalf("unexpected callback for id %d", id)
	case <-time.After(100 * time.Millisecond):
	}
}
