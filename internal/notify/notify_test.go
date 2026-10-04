package notify

import (
	"os/exec"
	"testing"
)

func fakeLookPath(available map[string]string) func(string) (string, error) {
	return func(name string) (string, error) {
		if p, ok := available[name]; ok {
			return p, nil
		}
		return "", exec.ErrNotFound
	}
}

func fakeExists(files map[string]bool) func(string) bool {
	return func(path string) bool { return files[path] }
}

func TestSoundCommandPrefersCustomFile(t *testing.T) {
	look := fakeLookPath(map[string]string{"paplay": "/usr/bin/paplay"})
	exists := fakeExists(map[string]bool{"/tmp/custom.oga": true})

	cmd := soundCommand("/tmp/custom.oga", look, exists)
	if cmd == nil || cmd.Args[0] != "/usr/bin/paplay" || cmd.Args[1] != "/tmp/custom.oga" {
		t.Fatalf("cmd = %+v", cmd)
	}
}

func TestSoundCommandFallsBackToCanberra(t *testing.T) {
	look := fakeLookPath(map[string]string{"canberra-gtk-play": "/usr/bin/canberra-gtk-play"})
	exists := fakeExists(nil)

	cmd := soundCommand("", look, exists)
	if cmd == nil || cmd.Args[0] != "/usr/bin/canberra-gtk-play" || cmd.Args[1] != "-i" {
		t.Fatalf("cmd = %+v", cmd)
	}
}

func TestSoundCommandFallsBackToThemeFile(t *testing.T) {
	look := fakeLookPath(map[string]string{"paplay": "/usr/bin/paplay"})
	exists := fakeExists(map[string]bool{"/usr/share/sounds/freedesktop/stereo/message.oga": true})

	cmd := soundCommand("", look, exists)
	if cmd == nil || cmd.Args[1] != "/usr/share/sounds/freedesktop/stereo/message.oga" {
		t.Fatalf("cmd = %+v", cmd)
	}
}

func TestSoundCommandMissingPlayer(t *testing.T) {
	look := fakeLookPath(nil)
	exists := fakeExists(nil)
	if cmd := soundCommand("", look, exists); cmd != nil {
		t.Fatalf("expected nil cmd, got %+v", cmd)
	}
}

func TestSoundCommandCustomMissingFileFallsThrough(t *testing.T) {
	look := fakeLookPath(map[string]string{"canberra-gtk-play": "/usr/bin/canberra-gtk-play"})
	exists := fakeExists(nil) // custom path does not exist
	cmd := soundCommand("/tmp/does-not-exist.oga", look, exists)
	if cmd == nil || cmd.Args[0] != "/usr/bin/canberra-gtk-play" {
		t.Fatalf("cmd = %+v", cmd)
	}
}

func TestFileExistsOnRealPaths(t *testing.T) {
	if !fileExists("/usr/bin/paplay") {
		t.Skip("paplay not installed on this machine")
	}
	if fileExists("/definitely/not/here") {
		t.Error("nonexistent path reported as existing")
	}
}
