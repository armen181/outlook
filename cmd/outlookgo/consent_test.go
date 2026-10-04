package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"outlookgo/internal/auth"
	"outlookgo/internal/config"
)

func TestPrintConsentHintOnlyForDefaultClient(t *testing.T) {
	var buf strings.Builder
	old := stderrWriter
	stderrWriter = &buf
	t.Cleanup(func() { stderrWriter = old })

	printConsentHint(config.Account{Email: "a@b.com", Tenant: "contoso.com"})
	out := buf.String()
	if !strings.Contains(out, "--client-id outlook") {
		t.Fatalf("hint missing: %q", out)
	}

	// Preset clients must not nag.
	buf.Reset()
	printConsentHint(config.Account{Email: "a@b.com", ClientID: "outlook"})
	if buf.Len() != 0 {
		t.Fatalf("unexpected hint for preset client: %q", buf.String())
	}
}

func TestConsentAwareError(t *testing.T) {
	acct := config.Account{Email: "a@b.com", Tenant: "dilax.com"}

	plain := errors.New("connection reset")
	if got := consentAwareError(acct, plain); got != plain {
		t.Errorf("plain errors must pass through, got %v", got)
	}

	consent := fmt.Errorf("token exchange failed: access_denied: AADSTS65001: not consented")
	got := consentAwareError(acct, consent)
	if !strings.Contains(got.Error(), "adminconsent?client_id="+auth.DefaultClientID) {
		t.Errorf("missing admin consent URL: %v", got)
	}
	if !strings.Contains(got.Error(), "--client-id outlook") {
		t.Errorf("missing outlook suggestion: %v", got)
	}
	if !errors.Is(got, consent) {
		t.Errorf("wrapped error must retain the cause")
	}
}
