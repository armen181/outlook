package graph

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"outlookgo/internal/auth"
	"outlookgo/internal/config"
	"strings"
)

// Client is a mail API client. In REST mode it targets the legacy Outlook
// REST v2 API (PascalCase payloads) instead of Microsoft Graph.
type Client struct {
	hc      *http.Client
	mailbox string // account key, scopes process-wide caches
	Base    string
	REST    bool
}

// NewClient builds a client for an account using stored OAuth tokens; the
// API (Graph or legacy Outlook REST) follows the account's sign-in identity.
func NewClient(acct config.Account) *Client {
	return NewClientFor(acct)
}

// NewClientWithHTTP is used for tests and custom endpoints.
func NewClientWithHTTP(hc *http.Client) *Client {
	return &Client{hc: hc, Base: BaseURL}
}
func (c *Client) do(ctx context.Context, method, pathOrURL string, body any, out any) error {
	return c.doH(ctx, method, pathOrURL, nil, body, out)
}

// doH is do with extra request headers (e.g. Prefer: outlook.timezone).
func (c *Client) doH(ctx context.Context, method, pathOrURL string, headers map[string]string, body any, out any) error {
	u := pathOrURL
	if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
		u = c.Base + u
	}

	var rdr io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rdr)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "outlookgo/0.1")
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := c.hc.Do(req)
	if err != nil {
		var authErr *auth.Error
		if errors.As(err, &authErr) {
			return authErr
		}
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		apiErr := &APIError{Status: resp.StatusCode, Message: strings.TrimSpace(string(raw))}
		var oe odataError
		if json.Unmarshal(raw, &oe) == nil && oe.Error.Message != "" {
			apiErr.Code = oe.Error.Code
			apiErr.Message = oe.Error.Message
		}
		return apiErr
	}
	if out == nil || resp.StatusCode == http.StatusNoContent {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	if w, ok := out.(io.Writer); ok {
		_, err = io.Copy(w, resp.Body)
		return err
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// Me returns the signed-in user's profile.
func (c *Client) Me(ctx context.Context) (*User, error) {
	var raw struct {
		ID                string `json:"id"`
		DisplayName       string `json:"displayName"`
		Mail              string `json:"mail"`
		UserPrincipalName string `json:"userPrincipalName"`
		EmailAddress      string `json:"emailAddress"` // legacy Outlook REST
	}
	if err := c.do(ctx, http.MethodGet, "/me", nil, &raw); err != nil {
		return nil, err
	}
	u := &User{ID: raw.ID, DisplayName: raw.DisplayName, Mail: raw.Mail, UserPrincipalName: raw.UserPrincipalName}
	if u.Mail == "" {
		u.Mail = raw.EmailAddress
	}
	return u, nil
}
