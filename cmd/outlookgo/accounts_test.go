package main

import (
	"outlookgo/internal/config"
	"strings"
	"testing"
)

func TestAccountsJSONAndLogoutUnknown(t *testing.T) {
	testEnv(t)
	seedAccount(t, config.Account{Email: "json@example.com", Protocol: config.ProtocolGraph})

	out, err := captureStdout(t, func() error { return cmdAccounts([]string{"--json"}) })
	if err != nil || !strings.Contains(out, `"json@example.com"`) {
		t.Fatalf("out=%q err=%v", out, err)
	}
	if err := cmdLogout([]string{"nobody@example.com"}); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("err = %v", err)
	}
}
