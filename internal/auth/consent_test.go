package auth

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"outlookgo/internal/config"
)

func TestResolveClientID(t *testing.T) {
	cases := map[string]string{
		"":                                     DefaultClientID,
		"graph":                                DefaultClientID,
		"OUTLOOK":                              ClientOutlook,
		"outlook":                              ClientOutlook,
		"office":                               ClientOffice,
		" Microsoft.Office ":                   "Microsoft.Office", // unknown values pass through trimmed
		"11111111-2222-3333-4444-555555555555": "11111111-2222-3333-4444-555555555555",
	}
	for in, want := range cases {
		if got := ResolveClientID(in); got != want {
			t.Errorf("ResolveClientID(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestClientIDForUsesPresets(t *testing.T) {
	acct := config.Account{Email: "a@b.com", ClientID: "outlook"}
	if got := ClientIDFor(acct); got != ClientOutlook {
		t.Errorf("ClientIDFor(outlook) = %q", got)
	}
	acct.ClientID = ""
	if got := ClientIDFor(acct); got != DefaultClientID {
		t.Errorf("ClientIDFor(empty) = %q", got)
	}
}

func TestIsConsentError(t *testing.T) {
	consentErrors := []error{
		fmt.Errorf("token exchange failed: access_denied: AADSTS65001: The user or administrator has not consented"),
		fmt.Errorf("AADSTS65001"),
		errors.New("This app requires your admin's approval"),
		errors.New("consent_required"),
		errors.New("Approval required"),
	}
	for _, err := range consentErrors {
		if !IsConsentError(err) {
			t.Errorf("expected consent error for %v", err)
		}
	}
	if IsConsentError(nil) {
		t.Error("nil must not be a consent error")
	}
	for _, err := range []error{errors.New("network unreachable"), errors.New("invalid_grant")} {
		if IsConsentError(err) {
			t.Errorf("unexpected consent error for %v", err)
		}
	}
}

func TestConsentHelp(t *testing.T) {
	help := ConsentHelp("dilax.com", ClientOutlook)
	for _, want := range []string{
		"--client-id outlook",
		"https://login.microsoftonline.com/dilax.com/adminconsent?client_id=" + ClientOutlook,
		"admin",
	} {
		if !strings.Contains(help, want) {
			t.Errorf("help missing %q:\n%s", want, help)
		}
	}
	// Empty tenant/client fall back sensibly.
	fallback := ConsentHelp("", "")
	if !strings.Contains(fallback, "/common/adminconsent?client_id="+DefaultClientID) {
		t.Errorf("fallback = %s", fallback)
	}
}
