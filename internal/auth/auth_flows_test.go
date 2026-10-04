package auth

import (
	"net/url"
	"outlookgo/internal/testutil"
	"strings"
	"testing"
	"time"
)

func waitForAuthorizeURL(t *testing.T, buf *safeBuffer) url.Values {
	t.Helper()
	testutil.WaitFor(t, 5*time.Second, "the authorize URL", func() bool {
		return strings.Contains(buf.String(), "/authorize?")
	})
	return parseAuthorizeURL(t, buf.String())
}
