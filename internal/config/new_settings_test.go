package config

import (
	"encoding/json"
	"testing"
)

func TestSettingsFromOlderVersionsKeepNewDefaults(t *testing.T) {
	s := DefaultSettings()
	var raw map[string]json.RawMessage
	stored := `{"mail":{"refreshSeconds":30,"confirmDelete":false},"desktop":{"trayIcon":false},"calendar":{"defaultView":"month"}}`
	if err := json.Unmarshal([]byte(stored), &raw); err != nil {
		t.Fatal(err)
	}
	s.ApplyJSON(raw)
	if !s.Mail.MarkReadOnOpen || !s.Desktop.FreeMemory || s.Desktop.HardwareAcceleration || s.Calendar.WeekStart != "auto" || s.MCP.Port != DefaultMCPPort {
		t.Errorf("new options lost their defaults: %+v", s)
	}
	if s.Mail.ConfirmDelete || s.Desktop.TrayIcon || s.Calendar.DefaultView != "month" {
		t.Errorf("stored values lost: %+v", s)
	}
}

func TestWeekStartIsValidated(t *testing.T) {
	for in, want := range map[string]string{"": "auto", "Monday": "monday", " sunday ": "sunday", "saturday": "saturday", "tuesday": ""} {
		s := DefaultSettings()
		s.Calendar.WeekStart = in
		err := validateSettings(&s)
		if (err != nil) != (want == "") || (err == nil && s.Calendar.WeekStart != want) {
			t.Errorf("%q: got %q, %v, want %q", in, s.Calendar.WeekStart, err, want)
		}
	}
}
