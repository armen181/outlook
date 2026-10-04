package auth

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"outlookgo/internal/config"
	"runtime"
	"time"
)

// Error is a clean, user-facing authentication error that callers can unwrap.
type Error struct{ Msg string }

func (e *Error) Error() string { return e.Msg }

type transport struct {
	base http.RoundTripper
	ts   *TokenSource
}

func (tr *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	tok, err := tr.ts.AccessToken(req.Context(), false)
	if err != nil {
		return nil, &Error{Msg: err.Error()}
	}
	req2 := req.Clone(req.Context())
	req2.Header.Set("Authorization", "Bearer "+tok)

	resp, err := tr.base.RoundTrip(req2)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusUnauthorized {
		return resp, nil
	}

	// Retry once with a forced refresh.
	_ = resp.Body.Close()
	tok, err = tr.ts.AccessToken(req.Context(), true)
	if err != nil {
		return nil, &Error{Msg: err.Error()}
	}
	req3 := req.Clone(req.Context())
	if req.GetBody != nil {
		body, err := req.GetBody()
		if err != nil {
			return nil, err
		}
		req3.Body = body
	}
	req3.Header.Set("Authorization", "Bearer "+tok)
	return tr.base.RoundTrip(req3)
}

// NewHTTPClient returns an HTTP client that attaches (and refreshes) bearer tokens.
func NewHTTPClient(acct config.Account, scopes []string) *http.Client {
	return &http.Client{
		Timeout: 60 * time.Second,
		Transport: &transport{
			base: http.DefaultTransport,
			ts:   NewTokenSource(acct, scopes),
		},
	}
}

func OpenBrowser(u string) error {
	if os.Getenv("OUTLOOKGO_NO_BROWSER") != "" {
		return nil
	}
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", u).Start()
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", u).Start()
	default:
		if _, err := exec.LookPath("xdg-open"); err == nil {
			return exec.Command("xdg-open", u).Start()
		}
		return fmt.Errorf("xdg-open not found")
	}
}
