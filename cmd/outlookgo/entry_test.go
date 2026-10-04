package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestRunDispatchAllCommands drives every command through run() with no
// arguments. Each one must fail fast (usage/no-account errors) without network.
func TestRunDispatchAllCommands(t *testing.T) {
	testEnv(t)

	// Commands that print a listing and succeed without accounts.
	if _, _, code := runCaptured(t, "accounts"); code != 0 {
		t.Errorf("accounts exit code = %d", code)
	}
	if _, _, code := runCaptured(t, "help"); code != 0 {
		t.Errorf("help exit code = %d", code)
	}

	for _, cmd := range []string{
		"login", "logout", "default", "me", "folders", "list", "read",
		"send", "reply", "forward", "move", "delete", "mark", "search", "attachments",
	} {
		if _, _, code := runCaptured(t, cmd); code != 1 {
			t.Errorf("%s exit code = %d, want 1", cmd, code)
		}
	}
}

// TestMainEntrypoint runs the real main() in a subprocess and checks exit codes.
func TestMainEntrypoint(t *testing.T) {
	if os.Getenv("OUTLOOKGO_MAIN_TEST") == "1" {
		os.Args = []string{"outlookgo", os.Getenv("OUTLOOKGO_MAIN_CMD")}
		main()
		return
	}

	cases := []struct {
		cmd      string
		wantCode int
		wantOut  string
	}{
		{"version", 0, "outlookgo"},
		{"help", 0, "Usage:"},
		{"no-such-command", 2, "unknown command"},
	}
	for _, tc := range cases {
		t.Run(tc.cmd, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=TestMainEntrypoint")
			cmd.Env = append(os.Environ(),
				"OUTLOOKGO_MAIN_TEST=1",
				"OUTLOOKGO_MAIN_CMD="+tc.cmd,
				"OUTLOOKGO_CONFIG_DIR="+t.TempDir(),
			)
			out, err := cmd.CombinedOutput()
			code := 0
			if exitErr, ok := err.(*exec.ExitError); ok {
				code = exitErr.ExitCode()
			} else if err != nil {
				t.Fatalf("run: %v", err)
			}
			if code != tc.wantCode {
				t.Errorf("exit code = %d, want %d (out=%q)", code, tc.wantCode, out)
			}
			if !strings.Contains(string(out), tc.wantOut) {
				t.Errorf("output %q missing %q", out, tc.wantOut)
			}
		})
	}
}
