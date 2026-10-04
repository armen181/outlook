package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"outlookgo/internal/config"
)

func TestInstallTargets(t *testing.T) {
	dataHome := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dataHome)

	p, err := installTargets()
	if err != nil {
		t.Fatal(err)
	}
	if p.desktop != filepath.Join(dataHome, "applications", "outlookgo.desktop") {
		t.Errorf("desktop = %q", p.desktop)
	}
	if p.iconSvg != filepath.Join(dataHome, "icons", "hicolor", "scalable", "apps", "outlookgo.svg") {
		t.Errorf("svg = %q", p.iconSvg)
	}
	if p.iconPng != filepath.Join(dataHome, "icons", "hicolor", "256x256", "apps", "outlookgo.png") {
		t.Errorf("png = %q", p.iconPng)
	}
	if !filepath.IsAbs(p.binPath) {
		t.Errorf("bin = %q", p.binPath)
	}
}

func TestInstallDesktopEntryWritesFiles(t *testing.T) {
	dataHome := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dataHome)

	if err := installDesktopEntry(); err != nil {
		t.Fatal(err)
	}
	entry, err := os.ReadFile(filepath.Join(dataHome, "applications", "outlookgo.desktop"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(entry)
	for _, want := range []string{"[Desktop Entry]", "Name=Outlook Go", "Exec=/", "Icon=outlookgo", "Categories=Network;Email;Office;"} {
		if !strings.Contains(text, want) {
			t.Errorf("desktop entry missing %q:\n%s", want, text)
		}
	}
	svg, err := os.ReadFile(filepath.Join(dataHome, "icons", "hicolor", "scalable", "apps", "outlookgo.svg"))
	if err != nil || !strings.Contains(string(svg), "<svg") {
		t.Errorf("svg icon invalid: %v", err)
	}
	png, err := os.ReadFile(filepath.Join(dataHome, "icons", "hicolor", "256x256", "apps", "outlookgo.png"))
	if err != nil || len(png) < 100 {
		t.Errorf("png icon invalid: %v (%d bytes)", err, len(png))
	}
}

func TestDesktopEntryFormatting(t *testing.T) {
	entry := fmt.Sprintf(desktopEntry, "/opt/outlookgo-desktop")
	if !strings.Contains(entry, "Exec=/opt/outlookgo-desktop\n") {
		t.Errorf("entry = %q", entry)
	}
	if !strings.Contains(entry, "StartupNotify=true\n") {
		t.Errorf("entry should set StartupNotify: %q", entry)
	}
	// The window manager matches the window to this entry by WM class, which is
	// what makes the launcher/taskbar show the app icon.
	if !strings.Contains(entry, "StartupWMClass=outlookgo\n") {
		t.Errorf("entry should set StartupWMClass: %q", entry)
	}
}

func TestNotifyExistingInstanceWithoutSocket(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", dir)
	if notifyExistingInstance() {
		t.Error("expected no running instance")
	}
}

func TestEmbeddedIconValid(t *testing.T) {
	if len(iconPNG) < 100 {
		t.Fatalf("icon too small: %d bytes", len(iconPNG))
	}
	if string(iconPNG[1:4]) != "PNG" {
		t.Error("embedded icon is not a PNG")
	}
}

func TestCloseToTrayDefault(t *testing.T) {
	// Closing the window must hide to the tray unless the user turns it off.
	if !config.DefaultSettings().Desktop.CloseToTray {
		t.Error("closeToTray should default to true")
	}
}
