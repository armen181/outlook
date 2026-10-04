package server

import (
	"net/http"
	"testing"

	"outlookgo/internal/config"
)

func TestSettingsAPIDefaultsAndUpdate(t *testing.T) {
	testConfigDir(t)
	s := newTestServer(t)

	// Defaults come back when nothing was ever stored.
	code, body := doJSON(t, testHandler(s), "GET", "/api/settings", nil)
	if code != 200 {
		t.Fatalf("code = %d", code)
	}
	settings := body["settings"].(map[string]any)
	appearance := settings["appearance"].(map[string]any)
	if appearance["theme"] != "auto" || appearance["listWidth"] != "full" {
		t.Fatalf("appearance = %v", appearance)
	}
	notifications := settings["notifications"].(map[string]any)
	if notifications["desktop"] != true || notifications["pollSeconds"] != float64(30) {
		t.Fatalf("notifications = %v", notifications)
	}

	// Update a few fields.
	update := map[string]any{
		"appearance":    map[string]any{"theme": "dark", "listWidth": "comfortable"},
		"notifications": map[string]any{"desktop": true, "mail": false, "calendar": true, "calendarMinutes": 15, "sound": false, "preview": true, "pollSeconds": 60},
		"mail":          map[string]any{"refreshSeconds": 30, "confirmDelete": false},
		"desktop":       map[string]any{"trayIcon": true, "closeToTray": true, "startMinimized": false},
	}
	code, body = doJSON(t, testHandler(s), "PUT", "/api/settings", update)
	if code != 200 || body["ok"] != true {
		t.Fatalf("update code=%d body=%v", code, body)
	}

	// Values are persisted to disk and readable again.
	code, body = doJSON(t, testHandler(s), "GET", "/api/settings", nil)
	if code != 200 {
		t.Fatal(code)
	}
	settings = body["settings"].(map[string]any)
	appearance = settings["appearance"].(map[string]any)
	notifications = settings["notifications"].(map[string]any)
	mail := settings["mail"].(map[string]any)
	desktop := settings["desktop"].(map[string]any)
	if appearance["theme"] != "dark" || appearance["listWidth"] != "comfortable" {
		t.Errorf("appearance = %v", appearance)
	}
	if notifications["mail"] != false || notifications["pollSeconds"] != float64(60) || notifications["calendarMinutes"] != float64(15) {
		t.Errorf("notifications = %v", notifications)
	}
	if mail["confirmDelete"] != false || mail["refreshSeconds"] != float64(30) {
		t.Errorf("mail = %v", mail)
	}
	if desktop["closeToTray"] != true {
		t.Errorf("desktop = %v", desktop)
	}

	// Reloading the config from disk sees the same settings.
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.EffectiveSettings(); got.Appearance.Theme != "dark" || !got.Desktop.CloseToTray {
		t.Errorf("persisted settings = %+v", got)
	}
}

func TestSettingsAPIValidation(t *testing.T) {
	testConfigDir(t)
	s := newTestServer(t)

	code, body := doJSON(t, testHandler(s), "PUT", "/api/settings", map[string]any{
		"appearance": map[string]any{"theme": "neon"},
	})
	if code != http.StatusBadRequest {
		t.Fatalf("invalid theme code = %d body=%v", code, body)
	}

	// Clamping: pollSeconds is raised to the minimum.
	code, body = doJSON(t, testHandler(s), "PUT", "/api/settings", map[string]any{
		"notifications": map[string]any{"pollSeconds": 1},
	})
	if code != 200 {
		t.Fatalf("clamp update code = %d", code)
	}
	settings := body["settings"].(map[string]any)
	notifications := settings["notifications"].(map[string]any)
	if notifications["pollSeconds"] != float64(10) {
		t.Errorf("pollSeconds = %v", notifications["pollSeconds"])
	}

	// Method check.
	if rec := doRawNoAuth(t, s, "DELETE", "/api/settings"); rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated delete code = %d", rec.Code)
	}
	if code, _ := doJSON(t, testHandler(s), "DELETE", "/api/settings", nil); code != http.StatusMethodNotAllowed {
		t.Errorf("delete code = %d", code)
	}
}
