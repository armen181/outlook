package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	"outlookgo/internal/config"
)

// ErrAuthorizationPending is returned by PollDeviceCodeOnce while the user has
// not finished signing in yet.
var ErrAuthorizationPending = errors.New("authorization pending")

// ErrSlowDown is returned by PollDeviceCodeOnce when the identity provider asks
// the client to poll less frequently.
var ErrSlowDown = errors.New("slow down")

// DeviceCodeChallenge is an issued device-code challenge.
type DeviceCodeChallenge struct {
	DeviceCode              string
	UserCode                string
	VerificationURI         string
	VerificationURIComplete string // verification URI with the code pre-filled
	Message                 string
	Interval                int // seconds between polls
	ExpiresIn               int // seconds until the code expires
}

// ParseAppRedirect extracts the authorization code and state from an app
// redirect URL (msauth://…#code=…&state=…), returning a friendly error when
// the provider reported a failure instead.
func ParseAppRedirect(rawURL string) (code, state string, err error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "", "", fmt.Errorf("that does not look like a redirect URL: %w", err)
	}
	values := u.Query()
	if values.Get("state") == "" && u.Fragment != "" {
		values, _ = url.ParseQuery(u.Fragment)
	}
	if e := values.Get("error"); e != "" {
		return "", "", fmt.Errorf("%s: %s", e, values.Get("error_description"))
	}
	code, state = values.Get("code"), values.Get("state")
	if code == "" || state == "" {
		return "", "", fmt.Errorf("the redirect URL contained no authorization code")
	}
	return code, state, nil
}

// StartDeviceCode requests a device code for the account's authority.
func StartDeviceCode(ctx context.Context, acct config.Account, scopes []string) (*DeviceCodeChallenge, error) {
	var dc struct {
		DeviceCode              string `json:"device_code"`
		UserCode                string `json:"user_code"`
		VerificationURI         string `json:"verification_uri"`
		VerificationURIComplete string `json:"verification_uri_complete"`
		Message                 string `json:"message"`
		ExpiresIn               int    `json:"expires_in"`
		Interval                int    `json:"interval"`
		Error                   string `json:"error"`
		ErrorDescription        string `json:"error_description"`
	}
	err := postForm(ctx, acct.Authority()+"/oauth2/v2.0/devicecode", url.Values{
		"client_id": {ClientIDFor(acct)},
		"scope":     {strings.Join(scopes, " ")},
	}, &dc)
	if err != nil {
		return nil, err
	}
	if dc.Error != "" {
		return nil, fmt.Errorf("device code request failed: %s: %s", dc.Error, dc.ErrorDescription)
	}
	if dc.DeviceCode == "" || dc.UserCode == "" {
		return nil, fmt.Errorf("device code response incomplete")
	}
	return &DeviceCodeChallenge{
		DeviceCode:              dc.DeviceCode,
		UserCode:                dc.UserCode,
		VerificationURI:         dc.VerificationURI,
		VerificationURIComplete: dc.VerificationURIComplete,
		Message:                 dc.Message,
		Interval:                dc.Interval,
		ExpiresIn:               dc.ExpiresIn,
	}, nil
}

// PollDeviceCodeOnce performs a single token poll for a device-code challenge.
// It returns ErrAuthorizationPending or ErrSlowDown while waiting. On success
// the token is stored and returned.
func PollDeviceCodeOnce(ctx context.Context, acct config.Account, deviceCode string) (*Token, error) {
	var tr tokenResponse
	err := postForm(ctx, acct.Authority()+"/oauth2/v2.0/token", url.Values{
		"grant_type":  {"urn:ietf:params:oauth:grant-type:device_code"},
		"client_id":   {ClientIDFor(acct)},
		"device_code": {deviceCode},
	}, &tr)
	if err != nil {
		return nil, err
	}
	switch tr.Error {
	case "":
		if tr.AccessToken == "" {
			return nil, fmt.Errorf("token endpoint returned no access token")
		}
		tok := tr.toToken()
		if err := SaveToken(acct.Key(), tok); err != nil {
			return nil, err
		}
		return tok, nil
	case "authorization_pending":
		return nil, ErrAuthorizationPending
	case "slow_down":
		return nil, ErrSlowDown
	case "expired_token":
		return nil, fmt.Errorf("device code expired, please retry")
	case "authorization_declined", "access_denied":
		return nil, fmt.Errorf("sign-in was declined")
	default:
		return nil, fmt.Errorf("token error: %s: %s", tr.Error, tr.ErrorDescription)
	}
}

// PKCESession holds the per-login PKCE secrets.
type PKCESession struct {
	Verifier  string
	Challenge string
	State     string
}

// NewPKCESession creates a fresh PKCE verifier/challenge/state triple.
func NewPKCESession() (*PKCESession, error) {
	verifierBytes := make([]byte, 48)
	if _, err := rand.Read(verifierBytes); err != nil {
		return nil, err
	}
	verifier := base64.RawURLEncoding.EncodeToString(verifierBytes)
	sum := sha256.Sum256([]byte(verifier))
	stateBytes := make([]byte, 16)
	if _, err := rand.Read(stateBytes); err != nil {
		return nil, err
	}
	return &PKCESession{
		Verifier:  verifier,
		Challenge: base64.RawURLEncoding.EncodeToString(sum[:]),
		State:     base64.RawURLEncoding.EncodeToString(stateBytes),
	}, nil
}

// AuthorizeURL builds the authorization request URL for a redirect URI.
func (s *PKCESession) AuthorizeURL(acct config.Account, scopes []string, redirectURI string) string {
	q := url.Values{
		"client_id":             {ClientIDFor(acct)},
		"response_type":         {"code"},
		"redirect_uri":          {redirectURI},
		"response_mode":         {"query"},
		"scope":                 {strings.Join(scopes, " ")},
		"state":                 {s.State},
		"code_challenge":        {s.Challenge},
		"code_challenge_method": {"S256"},
		"prompt":                {"select_account"},
	}
	return acct.Authority() + "/oauth2/v2.0/authorize?" + q.Encode()
}

// ExchangePKCECode exchanges an authorization code for tokens, validates the
// state, and stores the result.
func ExchangePKCECode(
	ctx context.Context, acct config.Account, scopes []string, s *PKCESession, code, redirectURI, returnedState string,
) (*Token, error) {
	if returnedState != s.State {
		return nil, fmt.Errorf("state mismatch (possible CSRF)")
	}
	var tr tokenResponse
	err := postForm(ctx, acct.Authority()+"/oauth2/v2.0/token", url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {ClientIDFor(acct)},
		"code":          {code},
		"redirect_uri":  {redirectURI},
		"code_verifier": {s.Verifier},
		"scope":         {strings.Join(scopes, " ")},
	}, &tr)
	if err != nil {
		return nil, err
	}
	if tr.Error != "" {
		return nil, fmt.Errorf("token exchange failed: %s: %s", tr.Error, tr.ErrorDescription)
	}
	tok := tr.toToken()
	if err := SaveToken(acct.Key(), tok); err != nil {
		return nil, err
	}
	return tok, nil
}

// DefaultLoopbackRedirect formats the Entra-accepted loopback redirect URI for
// a port (host "localhost", root path, any port).
func DefaultLoopbackRedirect(port int) string {
	return fmt.Sprintf("http://localhost:%d/", port)
}

// DeviceCodeLogin runs the OAuth 2.0 device code flow.
func DeviceCodeLogin(ctx context.Context, acct config.Account, scopes []string, out io.Writer) (*Token, error) {
	dc, err := StartDeviceCode(ctx, acct, scopes)
	if err != nil {
		return nil, err
	}

	fmt.Fprintf(out, "\n%s\n\n", dc.Message)
	if dc.VerificationURI != "" && dc.UserCode != "" {
		fmt.Fprintf(out, "  URL:  %s\n  Code: %s\n\n", dc.VerificationURI, dc.UserCode)
		_ = OpenBrowser(dc.VerificationURI)
	}

	interval := dc.Interval
	if interval <= 0 {
		interval = 5
	}
	deadline := time.Now().Add(time.Duration(dc.ExpiresIn) * time.Second)

	for {
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("device code expired, please retry")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Duration(interval) * time.Second):
		}

		tok, err := PollDeviceCodeOnce(ctx, acct, dc.DeviceCode)
		switch {
		case err == nil:
			return tok, nil
		case errors.Is(err, ErrAuthorizationPending):
			continue
		case errors.Is(err, ErrSlowDown):
			interval += 5
			continue
		default:
			return nil, err
		}
	}
}
