// Package config manages accounts and settings for the outlookgo client.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	ProtocolGraph = "graph"
	ProtocolIMAP  = "imap"

	AuthOAuth    = "oauth"
	AuthPassword = "password"
)

// Account describes a single mail account.
type Account struct {
	Name            string   `json:"name"`
	Email           string   `json:"email"`
	Protocol        string   `json:"protocol"`
	AuthMethod      string   `json:"auth_method,omitempty"`
	Tenant          string   `json:"tenant,omitempty"`
	ClientID        string   `json:"client_id,omitempty"`
	Cloud           string   `json:"cloud,omitempty"`
	Scopes          []string `json:"scopes,omitempty"`
	Resource        string   `json:"resource,omitempty"`
	Username        string   `json:"username,omitempty"`
	IMAPHost        string   `json:"imap_host,omitempty"`
	IMAPPort        int      `json:"imap_port,omitempty"`
	SMTPHost        string   `json:"smtp_host,omitempty"`
	SMTPPort        int      `json:"smtp_port,omitempty"`
	StartTLS        bool     `json:"starttls,omitempty"`
	SMTPImplicitTLS bool     `json:"smtp_implicit_tls,omitempty"`
}

// Config is the on-disk configuration.
type Config struct {
	DefaultAccount string    `json:"default_account,omitempty"`
	Accounts       []Account `json:"accounts"`
	Settings       *Settings `json:"settings,omitempty"`

	// settingsRaw keeps the settings exactly as stored on disk so partial
	// settings blocks (e.g. only "auth") do not zero out other defaults.
	settingsRaw map[string]json.RawMessage
}

// Dir returns the configuration directory.
func Dir() (string, error) {
	if d := os.Getenv("OUTLOOKGO_CONFIG_DIR"); d != "" {
		return d, nil
	}
	if d := os.Getenv("XDG_CONFIG_HOME"); d != "" {
		return filepath.Join(d, "outlookgo"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "outlookgo"), nil
}

// Path returns the configuration file path.
func Path() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

// TokensDir returns the directory holding OAuth tokens.
func TokensDir() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "tokens"), nil
}

// Load reads the configuration, returning an empty config when none exists.
func Load() (*Config, error) {
	p, err := Path()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		return &Config{}, nil
	}
	if err != nil {
		return nil, err
	}
	var c Config
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("parse %s: %w", p, err)
	}
	var shadow struct {
		Settings map[string]json.RawMessage `json:"settings"`
	}
	if err := json.Unmarshal(data, &shadow); err == nil {
		c.settingsRaw = shadow.Settings
	}
	return &c, nil
}

// Save writes the configuration atomically. Settings are always persisted in
// their effective (default-filled) form so a partial settings block can never
// be rewritten with zero values.
func (c *Config) Save() error {
	p, err := Path()
	if err != nil {
		return err
	}
	if c.Settings != nil {
		eff := c.EffectiveSettings()
		c.Settings = &eff
		c.settingsRaw = nil
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return WriteFileAtomic(p, data)
}

// Find resolves an account by name or email ("", "default" and "-" mean the default account).
// The result is a copy: it stays valid when accounts are added or removed.
func (c *Config) Find(ref string) (*Account, error) {
	if len(c.Accounts) == 0 {
		return nil, fmt.Errorf("no accounts configured, run: outlookgo login <email>")
	}
	if ref == "" || ref == "-" || ref == "default" {
		if c.DefaultAccount != "" {
			for i := range c.Accounts {
				if strings.EqualFold(c.Accounts[i].Email, c.DefaultAccount) || strings.EqualFold(c.Accounts[i].Name, c.DefaultAccount) {
					return c.accountCopy(i), nil
				}
			}
		}
		return c.accountCopy(0), nil
	}
	for i := range c.Accounts {
		if strings.EqualFold(c.Accounts[i].Name, ref) || strings.EqualFold(c.Accounts[i].Email, ref) {
			return c.accountCopy(i), nil
		}
	}
	return nil, fmt.Errorf("account %q not found", ref)
}

func (c *Config) accountCopy(i int) *Account {
	acct := c.Accounts[i]
	return &acct
}

// AddOrUpdate inserts or replaces an account keyed by email.
func (c *Config) AddOrUpdate(a Account) {
	for i := range c.Accounts {
		if strings.EqualFold(c.Accounts[i].Email, a.Email) {
			c.Accounts[i] = a
			return
		}
	}
	c.Accounts = append(c.Accounts, a)
	if c.DefaultAccount == "" {
		c.DefaultAccount = a.Email
	}
}

// Remove deletes an account by name or email.
func (c *Config) Remove(ref string) bool {
	for i := range c.Accounts {
		if strings.EqualFold(c.Accounts[i].Name, ref) || strings.EqualFold(c.Accounts[i].Email, ref) {
			removed := c.Accounts[i]
			c.Accounts = append(c.Accounts[:i:i], c.Accounts[i+1:]...)
			if strings.EqualFold(c.DefaultAccount, removed.Email) || strings.EqualFold(c.DefaultAccount, removed.Name) {
				c.DefaultAccount = ""
				if len(c.Accounts) > 0 {
					c.DefaultAccount = c.Accounts[0].Email
				}
			}
			return true
		}
	}
	return false
}

// Key returns a filesystem-safe identifier for the account's token storage.
func (a *Account) Key() string {
	var b strings.Builder
	for _, r := range strings.ToLower(a.Email) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '@' || r == '.' || r == '+' || r == '-' || r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	key := b.String()
	if key == "" {
		key = "account"
	}
	return key
}

// Authority returns the Microsoft Entra ID OAuth authority base (without the /oauth2/v2.0 suffix).
func (a *Account) Authority() string {
	return CloudBase(a.Cloud) + "/" + a.TenantOrDefault()
}

// TenantOrDefault returns the configured tenant or "common".
func (a *Account) TenantOrDefault() string {
	if a.Tenant != "" {
		return a.Tenant
	}
	return "common"
}

// CloudBase maps a cloud name to the Entra ID login host base. A full URL
// (https://…) is returned as-is, supporting sovereign and custom authorities.
func CloudBase(cloud string) string {
	if strings.HasPrefix(cloud, "https://") || strings.HasPrefix(cloud, "http://") {
		return strings.TrimRight(cloud, "/")
	}
	switch strings.ToLower(cloud) {
	case "", "public", "global":
		return "https://login.microsoftonline.com"
	case "us", "gov":
		return "https://login.microsoftonline.us"
	case "cn", "china":
		return "https://login.partner.microsoftonline.cn"
	case "de", "germany":
		return "https://login.microsoftonline.de"
	default:
		return "https://login.microsoftonline.com"
	}
}
