package main

import (
	"outlookgo/internal/config"
	"strings"
	"testing"
)

func TestCommandArgumentErrors(t *testing.T) {
	testEnv(t)
	seedAccount(t, config.Account{Email: "a@b.com", Protocol: config.ProtocolGraph})

	cases := []struct {
		name string
		fn   func() error
		want string
	}{
		{"read missing id", func() error { return cmdRead(nil) }, "usage"},
		{"send missing to", func() error { return cmdSend([]string{"--subject", "s", "--body", "b"}) }, "usage"},
		{"send missing body", func() error { return cmdSend([]string{"--to", "x@y.com"}) }, "usage"},
		{"reply missing id", func() error { return cmdReply(nil) }, "usage"},
		{"forward missing to", func() error { return cmdForward([]string{"msg1"}) }, "usage"},
		{"move missing dest", func() error { return cmdMove([]string{"msg1"}) }, "usage"},
		{"delete missing id", func() error { return cmdDelete(nil) }, "usage"},
		{"mark missing id", func() error { return cmdMark(nil) }, "usage"},
		{"search missing query", func() error { return cmdSearch(nil) }, "usage"},
		{"attachments missing id", func() error { return cmdAttachments(nil) }, "usage"},
		{"logout missing email", func() error { return cmdLogout(nil) }, "usage"},
		{"default missing email", func() error { return cmdDefault(nil) }, "usage"},
		{"unknown account", func() error { return cmdFolders([]string{"nobody@nowhere.com"}) }, "not found"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := captureStdout(t, tc.fn)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v (want %q)", err, tc.want)
			}
		})
	}
}

func TestNotSignedInErrors(t *testing.T) {
	testEnv(t)
	seedAccount(t, config.Account{Email: "nocreds@example.com", Protocol: config.ProtocolIMAP, AuthMethod: config.AuthPassword})
	_, err := captureStdout(t, func() error { return cmdFolders(nil) })
	if err == nil || !strings.Contains(err.Error(), "no credentials stored") {
		t.Fatalf("err = %v", err)
	}
}

func TestRunDispatch(t *testing.T) {
	testEnv(t)

	if out, _, code := runCaptured(t); code != 2 || !strings.Contains(out, "Usage:") {
		t.Errorf("no-args code=%d out=%q", code, out)
	}
	if out, _, code := runCaptured(t, "help"); code != 0 || !strings.Contains(out, "Usage:") {
		t.Errorf("help code=%d out=%q", code, out)
	}
	if out, _, code := runCaptured(t, "version"); code != 0 || !strings.Contains(out, "outlookgo") {
		t.Errorf("version code=%d out=%q", code, out)
	}
	if _, errOut, code := runCaptured(t, "bogus-command"); code != 2 || !strings.Contains(errOut, "unknown command") {
		t.Errorf("bogus code=%d stderr=%q", code, errOut)
	}

	testEnv(t)
	seedAccount(t, config.Account{Email: "a@b.com", Protocol: config.ProtocolGraph})
	if _, _, code := runCaptured(t, "list", "--account", "does-not-exist"); code != 1 {
		t.Errorf("failing command exit code = %d", code)
	}
}
