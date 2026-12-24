package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"outlookgo/internal/config"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Token is a stored OAuth token. For IMAP password accounts, Password holds
// the account password instead (file permissions are 0600).
type Token struct {
	AccessToken  string    `json:"access_token,omitempty"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	TokenType    string    `json:"token_type,omitempty"`
	Scope        string    `json:"scope,omitempty"`
	ExpiresAt    time.Time `json:"expires_at"`
	Password     string    `json:"password,omitempty"`
}

// Valid reports whether the access token is usable for at least another minute.
func (t *Token) Valid() bool {
	return t.AccessToken != "" && time.Now().Before(t.ExpiresAt.Add(-time.Minute))
}

func tokenPath(key string) (string, error) {
	dir, err := config.TokensDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, key+".json"), nil
}

// LoadToken reads a stored token for the given key.
func LoadToken(key string) (*Token, error) {
	p, err := tokenPath(key)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var t Token
	if err := json.Unmarshal(data, &t); err != nil {
		return nil, fmt.Errorf("parse %s: %w", p, err)
	}
	return &t, nil
}

// SaveToken stores a token with 0600 permissions.
func SaveToken(key string, t *Token) error {
	p, err := tokenPath(key)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	return config.WriteFileAtomic(p, data)
}

// DeleteToken removes a stored token.
func DeleteToken(key string) error {
	p, err := tokenPath(key)
	if err != nil {
		return err
	}
	err = os.Remove(p)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

type tokenResponse struct {
	AccessToken      string `json:"access_token"`
	RefreshToken     string `json:"refresh_token"`
	TokenType        string `json:"token_type"`
	Scope            string `json:"scope"`
	ExpiresIn        int    `json:"expires_in"`
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
}

func (r *tokenResponse) toToken() *Token {
	return &Token{
		AccessToken:  r.AccessToken,
		RefreshToken: r.RefreshToken,
		TokenType:    r.TokenType,
		Scope:        r.Scope,
		ExpiresAt:    time.Now().Add(time.Duration(r.ExpiresIn) * time.Second),
	}
}

// oauthHTTPClient talks to the identity provider. Without the timeout a stalled
// connection would block every mail request waiting for the token.
var oauthHTTPClient = &http.Client{Timeout: 30 * time.Second}

func postForm(ctx context.Context, endpoint string, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := oauthHTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("oauth response (HTTP %d): %s", resp.StatusCode, truncate(string(body), 300))
	}
	return nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// Refresh exchanges a refresh token for a fresh access token.
func Refresh(ctx context.Context, acct config.Account, t *Token, scopes []string) (*Token, error) {
	if t.RefreshToken == "" {
		return nil, fmt.Errorf("no refresh token stored, run: outlookgo login %s", acct.Email)
	}
	authority := acct.Authority() + "/oauth2/v2.0"
	form := url.Values{
		"grant_type":    {"refresh_token"},
		"client_id":     {ClientIDFor(acct)},
		"refresh_token": {t.RefreshToken},
	}
	if scopes = grantedScopes(scopes, t.Scope); len(scopes) > 0 {
		form.Set("scope", strings.Join(scopes, " "))
	}
	var tr tokenResponse
	if err := postForm(ctx, authority+"/token", form, &tr); err != nil {
		return nil, err
	}
	if tr.Error != "" {
		return nil, fmt.Errorf("token refresh failed: %s: %s", tr.Error, tr.ErrorDescription)
	}
	nt := tr.toToken()
	if nt.RefreshToken == "" {
		nt.RefreshToken = t.RefreshToken
	}
	return nt, SaveToken(acct.Key(), nt)
}

// EnsureValid loads the stored token, refreshing it when needed.
func EnsureValid(ctx context.Context, acct config.Account, scopes []string) (*Token, error) {
	t, err := LoadToken(acct.Key())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("not signed in for %s, run: outlookgo login %s", acct.Email, acct.Email)
		}
		return nil, err
	}
	if t.Valid() {
		return t, nil
	}
	return refreshShared(ctx, acct, t, scopes)
}

// TokenSource yields valid access tokens, refreshing as needed.
type TokenSource struct {
	acct   config.Account
	scopes []string

	mu  sync.Mutex
	tok *Token
}

// NewTokenSource creates a TokenSource and loads any stored token.
func NewTokenSource(acct config.Account, scopes []string) *TokenSource {
	ts := &TokenSource{acct: acct, scopes: scopes}
	if t, err := LoadToken(acct.Key()); err == nil {
		ts.tok = t
	}
	return ts
}

// AccessToken returns a valid access token, refreshing it when necessary.
func (ts *TokenSource) AccessToken(ctx context.Context, force bool) (string, error) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if ts.tok == nil {
		t, err := EnsureValid(ctx, ts.acct, ts.scopes)
		if err != nil {
			return "", err
		}
		ts.tok = t
	}
	if force || !ts.tok.Valid() {
		t, err := refreshShared(ctx, ts.acct, ts.tok, ts.scopes)
		if err != nil {
			return "", err
		}
		ts.tok = t
	}
	return ts.tok.AccessToken, nil
}

// RefreshToken returns the stored refresh token (used for IMAP XOAUTH2 flows that manage their own cache).
func (ts *TokenSource) RefreshToken() (string, error) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if ts.tok == nil {
		t, err := LoadToken(ts.acct.Key())
		if err != nil {
			return "", err
		}
		ts.tok = t
	}
	if ts.tok.RefreshToken == "" {
		return "", fmt.Errorf("no refresh token stored for %s", ts.acct.Email)
	}
	return ts.tok.RefreshToken, nil
}
