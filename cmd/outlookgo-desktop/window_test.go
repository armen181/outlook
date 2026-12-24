package main

import (
	"strings"
	"testing"
)

// fakeView records what the window is told to do.
type fakeView struct {
	log    []string
	timers []func()
	idle   string // answer of the page to "may you be unloaded?"
	asked  func() // runs while the page is asked
}

func (v *fakeView) Navigate(uri string) { v.log = append(v.log, "load "+uri) }
func (v *fakeView) RunJS(script string) { v.log = append(v.log, "run "+script) }
func (v *fakeView) EvalJS(string) string {
	if v.asked != nil {
		v.asked()
	}
	return v.idle
}
func (v *fakeView) Unload()                { v.log = append(v.log, "unload") }
func (v *fakeView) Present()               { v.log = append(v.log, "present") }
func (v *fakeView) Dispatch(fn func())     { fn() }
func (v *fakeView) After(_ int, fn func()) { v.timers = append(v.timers, fn) }
func (v *fakeView) take() (log string)     { log = strings.Join(v.log, "; "); v.log = nil; return log }
func (v *fakeView) fire() {
	timers := v.timers
	v.timers = nil
	for _, fn := range timers {
		fn()
	}
}

func TestHiddenWindowGivesItsMemoryBack(t *testing.T) {
	v := &fakeView{idle: "true"}
	enabled := true
	a := newAppWindow(v, "app://x", func() bool { return enabled })

	// Started in the tray: nothing is loaded until the window is needed.
	a.visibilityChanged(false)
	if got := v.take(); got != "" {
		t.Errorf("started hidden: %q", got)
	}
	a.visibilityChanged(true)
	if got := v.take(); got != "load app://x/?shell=desktop" {
		t.Errorf("first show: %q", got)
	}
	// Hidden only briefly.
	a.visibilityChanged(false)
	a.visibilityChanged(true)
	if v.fire(); v.take() != "" {
		t.Error("unloaded although it is visible again")
	}
	// Something is being written.
	v.idle = "false"
	a.visibilityChanged(false)
	if v.fire(); v.take() != "" {
		t.Error("unloaded although the page has unsaved work")
	}
	v.idle = "true"
	if v.fire(); v.take() != "unload" {
		t.Error("not unloaded once the page is idle")
	}
	a.visibilityChanged(true)
	if got := v.take(); got != "load app://x/?shell=desktop" {
		t.Errorf("shown again: %q", got)
	}
	enabled = false
	a.visibilityChanged(false)
	if v.fire(); v.take() != "" {
		t.Error("unloaded although it is switched off in the settings")
	}
}

// Asking the page keeps the window responsive, so it can be opened meanwhile.
func TestWindowOpenedWhileThePageIsAsked(t *testing.T) {
	v := &fakeView{idle: "true"}
	a := newAppWindow(v, "app://x", func() bool { return true })
	a.visibilityChanged(true)
	a.visibilityChanged(false)
	v.take()
	v.asked = func() { a.visibilityChanged(true) }
	if v.fire(); v.take() != "" || !a.loaded {
		t.Error("the page was unloaded although the window is visible")
	}
}

func TestOpenKeepsTheLoadedPage(t *testing.T) {
	v := &fakeView{}
	a := newAppWindow(v, "app://x", func() bool { return true })
	a.openMessage("a@x.com", "id/1&2")
	if got := v.take(); got != "load app://x/?account=a%40x.com&open=id%2F1%262&shell=desktop; present" {
		t.Errorf("not loaded yet: %q", got)
	}
	// A reload would throw away a message that is being written.
	a.openMessage("a@x.com", `id"</script>`)
	got := v.take()
	if strings.Contains(got, "load") || !strings.Contains(got, `openMessage("a@x.com","id\"\u003c/script\u003e")`) || !strings.HasSuffix(got, "present") {
		t.Errorf("already loaded: %q", got)
	}
	a.openSettings()
	if got := v.take(); !strings.Contains(got, "openSettings()") {
		t.Errorf("settings: %q", got)
	}
}

func TestCrashLoopStops(t *testing.T) {
	v := &fakeView{}
	a := newAppWindow(v, "app://x", func() bool { return true })
	a.visibilityChanged(true)
	v.take()
	for range 10 {
		a.crashed()
	}
	if n := strings.Count(v.take(), "load"); n != 3 {
		t.Errorf("reloaded %d times, want 3", n)
	}
}
