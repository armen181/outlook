package imapmail

import (
	"testing"

	"outlookgo/internal/config"
)

func TestSubmissionPortsUseTheRightEncryption(t *testing.T) {
	for _, tc := range []struct {
		name     string
		port     int
		implicit bool // the stored option
		want     bool
	}{
		{"465 is always encrypted from the start", 465, false, true},
		{"587 always starts in plain text, whatever was stored", 587, true, false},
		{"other ports follow the option", 2465, true, true},
		{"other ports default to STARTTLS", 2525, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			acct := config.Account{SMTPPort: tc.port, SMTPImplicitTLS: tc.implicit}
			if got := implicitTLS(&acct, tc.port); got != tc.want {
				t.Errorf("implicitTLS(port %d, option %v) = %v, want %v", tc.port, tc.implicit, got, tc.want)
			}
		})
	}
}
