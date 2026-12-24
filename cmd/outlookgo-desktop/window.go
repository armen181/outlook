package main

import (
	"encoding/json"
	"log"
	"net/url"
	"time"
)

// view is the native window as the shell uses it.
type view interface {
	Navigate(uri string)
	RunJS(script string)
	EvalJS(script string) string
	Unload()
	Present()
	Dispatch(fn func())
	After(ms int, fn func())
}

// unloadAfterMS is how long the window stays hidden before its page is
// discarded.
const unloadAfterMS = 5 * 60 * 1000

// appWindow decides when the page is loaded. It holds most of the memory the
// application uses, so it exists only while it is needed. The fields belong to
// the GTK main thread.
type appWindow struct {
	view       view
	origin     string
	freeMemory func() bool // the user's setting

	loaded  bool
	hidden  int // counts changes of visibility, so an old timer is recognised
	crashes []time.Time
}

func newAppWindow(v view, origin string, freeMemory func() bool) *appWindow {
	return &appWindow{view: v, origin: origin, freeMemory: freeMemory}
}

func (a *appWindow) load(query url.Values) {
	if query == nil {
		query = url.Values{}
	}
	query.Set("shell", "desktop")
	a.loaded = true
	a.view.Navigate(a.origin + "/?" + query.Encode())
}

func (a *appWindow) visibilityChanged(visible bool) {
	a.hidden++
	if visible {
		if !a.loaded {
			a.load(nil)
		}
		return
	}
	a.unloadLater(a.hidden)
}

func (a *appWindow) unloadLater(since int) {
	a.view.After(unloadAfterMS, func() {
		if a.hidden != since || !a.loaded || !a.freeMemory() {
			return
		}
		// The page keeps itself while something is open or being written.
		if a.view.EvalJS("String(!!window.ogShell && ogShell.canUnload())") != "true" {
			a.unloadLater(since)
			return
		}
		if a.hidden != since {
			return // opened while the page was asked
		}
		a.loaded = false
		a.view.Unload()
	})
}

// crashed brings the page back after its process died, unless it keeps dying.
func (a *appWindow) crashed() {
	now := time.Now()
	recent := a.crashes[:0]
	for _, t := range a.crashes {
		if now.Sub(t) < time.Minute {
			recent = append(recent, t)
		}
	}
	a.crashes = append(recent, now)
	log.Printf("the page's process ended unexpectedly")
	if len(a.crashes) > 3 {
		a.loaded = false // shown again when the window is reopened
		return
	}
	a.load(nil)
}

// show brings the window to the front and runs a page function, or loads the
// page with the equivalent query. A loaded page is kept: reloading it would
// discard a message being written.
func (a *appWindow) show(query url.Values, function string, args ...any) {
	a.view.Dispatch(func() {
		if !a.loaded {
			a.load(query)
		} else if function != "" {
			a.view.RunJS(jsCall(function, args...))
		}
		a.view.Present()
	})
}

func (a *appWindow) present()      { a.show(nil, "") }
func (a *appWindow) openSettings() { a.show(url.Values{"settings": {"1"}}, "openSettings") }

func (a *appWindow) openMessage(account, id string) {
	if id == "" {
		a.show(nil, "openInbox")
		return
	}
	a.show(url.Values{"account": {account}, "open": {id}}, "openMessage", account, id)
}

func (a *appWindow) openEvent(account string, ev apiEvent) {
	a.show(url.Values{"account": {account}, "event": {ev.ID}, "start": {ev.Start}}, "openEvent", account, ev.ID, ev.Start)
}

// refresh makes a loaded page fetch the current data.
func (a *appWindow) refresh() {
	a.view.Dispatch(func() {
		if a.loaded {
			a.view.RunJS(jsCall("refresh"))
		}
	})
}

// jsCall renders a call of one of the page's shell functions.
func jsCall(function string, args ...any) string {
	list := ""
	for i, arg := range args {
		if i > 0 {
			list += ","
		}
		data, _ := json.Marshal(arg) // escapes quotes and <, > as well
		list += string(data)
	}
	return "window.ogShell && ogShell." + function + "(" + list + ")"
}
