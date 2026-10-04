package config

import (
	"os"
	"testing"
)

func TestDefaultSettings(t *testing.T) {
	d := DefaultSettings()
	if !d.Notifications.Desktop || !d.Notifications.Mail || !d.Notifications.Calendar {
		t.Errorf("notifications should default on: %+v", d.Notifications)
	}
	if !d.Notifications.Sound || d.Notifications.SoundFile != "" {
		t.Errorf("sound defaults = %+v", d.Notifications)
	}
	if d.Notifications.PollSeconds != 30 || d.Notifications.CalendarMinutes != 10 {
		t.Errorf("intervals = %+v", d.Notifications)
	}
	if d.Appearance.Theme != "auto" || d.Appearance.ListWidth != "full" {
		t.Errorf("appearance = %+v", d.Appearance)
	}
	if d.Mail.RefreshSeconds != 60 || !d.Mail.ConfirmDelete {
		t.Errorf("mail = %+v", d.Mail)
	}
	if !d.Desktop.TrayIcon || !d.Desktop.CloseToTray || d.Desktop.StartMinimized {
		// Closing the window hides to the tray by default (the X button no
		// longer quits the app).
		t.Errorf("desktop = %+v", d.Desktop)
	}
}

func TestEffectiveSettingsDefaultsAndOverrides(t *testing.T) {
	c := &Config{}
	eff := c.EffectiveSettings()
	if eff.Appearance.Theme != "auto" || eff.Notifications.PollSeconds != 30 {
		t.Fatalf("missing settings should yield defaults, got %+v", eff)
	}

	// Stored settings win; unset scalars get defaults.
	c.Settings = &Settings{
		Appearance: AppearanceSettings{Theme: "dark"},
		Notifications: NotificationSettings{
			Desktop: false,
			Mail:    false,
		},
		Mail: MailSettings{ConfirmDelete: false},
	}
	eff = c.EffectiveSettings()
	if eff.Appearance.Theme != "dark" || eff.Appearance.ListWidth != "full" {
		t.Errorf("appearance = %+v", eff.Appearance)
	}
	if eff.Notifications.Desktop || eff.Notifications.Mail {
		t.Errorf("explicit false values must be preserved: %+v", eff.Notifications)
	}
	if eff.Notifications.PollSeconds != 30 {
		t.Errorf("poll default = %d", eff.Notifications.PollSeconds)
	}
	if eff.Mail.ConfirmDelete {
		t.Errorf("explicit confirmDelete=false must be preserved: %+v", eff.Mail)
	}
}

func TestSetSettingsValidation(t *testing.T) {
	c := &Config{}

	if err := c.SetSettings(Settings{Appearance: AppearanceSettings{Theme: "neon", ListWidth: "full"}}); err == nil {
		t.Error("invalid theme should error")
	}
	if err := c.SetSettings(Settings{Appearance: AppearanceSettings{Theme: "auto", ListWidth: "wide"}}); err == nil {
		t.Error("invalid list width should error")
	}

	in := Settings{
		Appearance:    AppearanceSettings{Theme: "DARK", ListWidth: "COMFORTABLE"},
		Notifications: NotificationSettings{PollSeconds: 2, CalendarMinutes: 999},
		Mail:          MailSettings{RefreshSeconds: 1},
	}
	if err := c.SetSettings(in); err != nil {
		t.Fatal(err)
	}
	got := c.EffectiveSettings()
	if got.Appearance.Theme != "dark" || got.Appearance.ListWidth != "comfortable" {
		t.Errorf("values should be normalised: %+v", got.Appearance)
	}
	if got.Notifications.PollSeconds != 10 {
		t.Errorf("pollSeconds clamp = %d", got.Notifications.PollSeconds)
	}
	if got.Notifications.CalendarMinutes != 240 {
		t.Errorf("calendarMinutes clamp = %d", got.Notifications.CalendarMinutes)
	}
	if got.Mail.RefreshSeconds != 15 {
		t.Errorf("refreshSeconds clamp = %d", got.Mail.RefreshSeconds)
	}
}

func TestSettingsPersistInConfigFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("OUTLOOKGO_CONFIG_DIR", dir)

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.SetSettings(Settings{
		Appearance:    AppearanceSettings{Theme: "light", ListWidth: "comfortable"},
		Notifications: NotificationSettings{Desktop: true, Mail: true, Calendar: false, CalendarMinutes: 15, Sound: false, Preview: false, PollSeconds: 45},
		Mail:          MailSettings{RefreshSeconds: 30, ConfirmDelete: false},
		Desktop:       DesktopSettings{TrayIcon: false, CloseToTray: true, StartMinimized: true},
	}); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}

	reloaded, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	got := reloaded.EffectiveSettings()
	if got.Appearance.Theme != "light" || got.Appearance.ListWidth != "comfortable" {
		t.Errorf("appearance = %+v", got.Appearance)
	}
	if got.Notifications.Sound || got.Notifications.Preview || got.Notifications.CalendarMinutes != 15 {
		t.Errorf("notifications = %+v", got.Notifications)
	}
	if got.Desktop.CloseToTray != true || got.Desktop.StartMinimized != true || got.Desktop.TrayIcon != false {
		t.Errorf("desktop = %+v", got.Desktop)
	}
}

func TestAuthClientIDValidation(t *testing.T) {
	c := &Config{}
	if err := c.SetSettings(Settings{Auth: AuthSettings{ClientID: "  Outlook "}}); err != nil {
		t.Fatal(err)
	}
	if got := c.EffectiveSettings().Auth.ClientID; got != "outlook" {
		t.Errorf("preset should be normalised, got %q", got)
	}

	guid := "11111111-2222-3333-4444-555555555555"
	if err := c.SetSettings(Settings{Auth: AuthSettings{ClientID: guid}}); err != nil {
		t.Fatal(err)
	}
	if got := c.EffectiveSettings().Auth.ClientID; got != guid {
		t.Errorf("custom client id = %q", got)
	}

	if err := c.SetSettings(Settings{Auth: AuthSettings{ClientID: ""}}); err != nil {
		t.Fatal(err)
	}
	if got := c.EffectiveSettings().Auth.ClientID; got != "" {
		t.Errorf("empty means automatic, got %q", got)
	}
}

func TestPartialSettingsKeepDefaults(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("OUTLOOKGO_CONFIG_DIR", dir)
	if err := os.WriteFile(dir+"/config.json", []byte(`{"accounts":[],"settings":{"auth":{"clientId":"outlook"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	got := cfg.EffectiveSettings()
	if got.Auth.ClientID != "outlook" {
		t.Errorf("auth = %+v", got.Auth)
	}
	// Everything else must still be the shipped default.
	if !got.Desktop.TrayIcon || !got.Notifications.Desktop || !got.Notifications.Mail ||
		!got.Notifications.Sound || !got.Mail.ConfirmDelete {
		t.Errorf("partial settings zeroed the defaults: %+v", got)
	}
	if got.Notifications.PollSeconds != 30 || got.Mail.RefreshSeconds != 60 {
		t.Errorf("intervals = %+v", got)
	}

	// A full save still round-trips, and turning things off explicitly sticks.
	full := DefaultSettings()
	full.Auth.ClientID = "outlook"
	full.Appearance = AppearanceSettings{Theme: "light", ListWidth: "full"}
	full.Mail = MailSettings{RefreshSeconds: 30, ConfirmDelete: false}
	full.Desktop = DesktopSettings{TrayIcon: false, CloseToTray: true, StartMinimized: false}
	if err := cfg.SetSettings(full); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	reloaded, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	final := reloaded.EffectiveSettings()
	if final.Desktop.TrayIcon != false || final.Desktop.CloseToTray != true || final.Mail.ConfirmDelete != false {
		t.Errorf("explicit values lost: %+v", final)
	}
	if !final.Notifications.Desktop {
		t.Errorf("notifications should default on: %+v", final.Notifications)
	}
}

func TestSaveNeverZeroesPartialSettings(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("OUTLOOKGO_CONFIG_DIR", dir)
	if err := os.WriteFile(dir+"/config.json", []byte(`{"accounts":[],"settings":{"auth":{"clientId":"outlook"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	// A sign-in start saves the account — settings must survive intact.
	cfg.AddOrUpdate(Account{Name: "a@corp.com", Email: "a@corp.com", Protocol: ProtocolGraph, AuthMethod: AuthOAuth, ClientID: "outlook"})
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}

	reloaded, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	got := reloaded.EffectiveSettings()
	if !got.Desktop.TrayIcon || !got.Notifications.Desktop || !got.Notifications.Sound || !got.Mail.ConfirmDelete {
		t.Errorf("Save zeroed defaults: %+v", got)
	}
	if got.Auth.ClientID != "outlook" {
		t.Errorf("auth lost: %+v", got.Auth)
	}
	if len(reloaded.Accounts) != 1 {
		t.Errorf("accounts = %+v", reloaded.Accounts)
	}
}

func TestCalendarDefaultView(t *testing.T) {
	if got := DefaultSettings().Calendar.DefaultView; got != "week" {
		t.Errorf("calendar should open in week view by default, got %q", got)
	}

	c := &Config{}
	if err := c.SetSettings(Settings{Calendar: CalendarSettings{DefaultView: "Month"}}); err != nil {
		t.Fatal(err)
	}
	if got := c.EffectiveSettings().Calendar.DefaultView; got != "month" {
		t.Errorf("view = %q", got)
	}

	if err := c.SetSettings(Settings{Calendar: CalendarSettings{DefaultView: "year"}}); err == nil {
		t.Error("an invalid view should be rejected")
	}

	// A config written before the setting existed keeps the new default.
	dir := t.TempDir()
	t.Setenv("OUTLOOKGO_CONFIG_DIR", dir)
	if err := os.WriteFile(dir+"/config.json", []byte(`{"accounts":[],"settings":{"mail":{"cacheMinutes":5}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.EffectiveSettings().Calendar.DefaultView; got != "week" {
		t.Errorf("older configs should default to week, got %q", got)
	}
}

func TestWindowControlsSetting(t *testing.T) {
	if got := DefaultSettings().Appearance.WindowControls; got != "auto" {
		t.Errorf("window controls should default to auto, got %q", got)
	}
	c := &Config{}
	if err := c.SetSettings(Settings{Appearance: AppearanceSettings{WindowControls: "LEFT"}}); err != nil {
		t.Fatal(err)
	}
	if got := c.EffectiveSettings().Appearance.WindowControls; got != "left" {
		t.Errorf("window controls = %q", got)
	}
	if err := c.SetSettings(Settings{Appearance: AppearanceSettings{WindowControls: "middle"}}); err == nil {
		t.Error("an invalid position should be rejected")
	}
}

func TestSignatureSetting(t *testing.T) {
	c := &Config{}
	if err := c.SetSettings(Settings{Mail: MailSettings{Signature: "<p>bye</p>"}}); err != nil {
		t.Fatal(err)
	}
	if got := c.EffectiveSettings(); got.Mail.Signature != "<p>bye</p>" {
		t.Errorf("signature = %q", got.Mail.Signature)
	}
}
