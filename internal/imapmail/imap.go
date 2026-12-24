// Package imapmail implements an IMAP + SMTP mail client with XOAUTH2 and
// password authentication, used for non-Microsoft or Microsoft 365 IMAP accounts.
package imapmail

import (
	"context"
	"crypto/tls"
	"fmt"
	"mime"
	"net"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-message/charset"

	"outlookgo/internal/auth"
	"outlookgo/internal/config"
)

// Default server settings per well-known provider.
type Provider struct {
	Name     string
	IMAPHost string
	IMAPPort int
	SMTPHost string
	SMTPPort int
}

// Providers maps common consumer providers to their server settings.
var Providers = map[string]Provider{
	"gmail":   {"Gmail", "imap.gmail.com", 993, "smtp.gmail.com", 465},
	"icloud":  {"iCloud", "imap.mail.me.com", 993, "smtp.mail.me.com", 587},
	"yahoo":   {"Yahoo", "imap.mail.yahoo.com", 993, "smtp.mail.yahoo.com", 465},
	"outlook": {"Outlook", "outlook.office365.com", 993, "smtp.office365.com", 587},
	"qq":      {"QQ Mail", "imap.qq.com", 993, "smtp.qq.com", 465},
	"163":     {"NetEase 163", "imap.163.com", 993, "smtp.163.com", 465},
	"126":     {"NetEase 126", "imap.126.com", 993, "smtp.126.com", 465},
}

// Secret carries the credential for a connection: an OAuth access token or a password.
type Secret struct {
	AccessToken string
	Password    string
}

// Client is an IMAP connection wrapper.
type Client struct {
	acct config.Account
	c    *imapclient.Client
	caps imap.CapSet
}

// dialFunc establishes the IMAP transport for connect.
type dialFunc func(addr string, tlsConfig *tls.Config) (*imapclient.Client, error)

// Connect opens and authenticates an IMAP connection.
func Connect(acct config.Account, secret Secret) (*Client, error) {
	return connect(acct, secret, nil)
}

func connect(acct config.Account, secret Secret, dial dialFunc) (*Client, error) {
	host := acct.IMAPHost
	port := acct.IMAPPort
	if port == 0 {
		port = 993
	}
	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))
	tlsConfig := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}

	if dial == nil {
		useStartTLS := acct.StartTLS || port == 143
		if useStartTLS {
			dial = func(addr string, tc *tls.Config) (*imapclient.Client, error) {
				return imapclient.DialStartTLS(addr, clientOptions(tc))
			}
		} else {
			dial = func(addr string, tc *tls.Config) (*imapclient.Client, error) {
				return imapclient.DialTLS(addr, clientOptions(tc))
			}
		}
	}
	c, err := dial(addr, tlsConfig)
	if err != nil {
		return nil, fmt.Errorf("connect %s: %w", addr, err)
	}

	if secret.AccessToken != "" {
		if err := c.Authenticate(&xoauth2Client{Username: usernameFor(acct), Token: secret.AccessToken}); err != nil {
			c.Close()
			return nil, fmt.Errorf("authenticate with XOAUTH2: %w", err)
		}
	} else {
		if err := c.Login(usernameFor(acct), secret.Password).Wait(); err != nil {
			c.Close()
			return nil, fmt.Errorf("login failed: %w", err)
		}
	}

	return &Client{acct: acct, c: c, caps: c.Caps()}, nil
}

// clientOptions decodes subjects and names in any charset, not only UTF-8.
func clientOptions(tc *tls.Config) *imapclient.Options {
	return &imapclient.Options{TLSConfig: tc, WordDecoder: &mime.WordDecoder{CharsetReader: charset.Reader}}
}

func usernameFor(acct config.Account) string {
	if acct.Username != "" {
		return acct.Username
	}
	return acct.Email
}

// SecretFor resolves the stored credential for an IMAP account: the password
// for password accounts, or a freshly refreshed OAuth access token otherwise.
func SecretFor(acct config.Account) (Secret, error) {
	tok, err := auth.LoadToken(acct.Key())
	if err != nil {
		return Secret{}, fmt.Errorf("no credentials stored for %s, run: outlookgo login %s", acct.Email, acct.Email)
	}
	if acct.AuthMethod == config.AuthPassword {
		if tok.Password == "" {
			return Secret{}, fmt.Errorf("no password stored for %s, run: outlookgo login %s --auth password", acct.Email, acct.Email)
		}
		return Secret{Password: tok.Password}, nil
	}
	ts := auth.NewTokenSource(acct, auth.ScopesFor(acct))
	access, err := ts.AccessToken(context.Background(), false)
	if err != nil {
		return Secret{}, err
	}
	return Secret{AccessToken: access}, nil
}

// Close logs out and closes the connection.
func (c *Client) Close() {
	_ = c.c.Logout().Wait()
	c.c.Close()
}

// --- reply / forward composition ---

// --- SMTP ---

// --- SASL XOAUTH2 ---
