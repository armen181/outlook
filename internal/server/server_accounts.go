package server

import (
	"fmt"
	"net/http"
	"outlookgo/internal/auth"
	"outlookgo/internal/config"
	"strings"
)

func (s *Server) account(ref string) (*config.Account, error) {
	s.cfgMu.RLock()
	defer s.cfgMu.RUnlock()
	return s.cfg.Find(ref)
}

// addAccount stores an account and persists the configuration.
func (s *Server) addAccount(acct config.Account) error {
	s.cfgMu.Lock()
	defer s.cfgMu.Unlock()
	s.cfg.AddOrUpdate(acct)
	return s.cfg.Save()
}

// removeAccount deletes an account (and its tokens) and persists the config.
func (s *Server) removeAccount(ref string) error {
	s.cfgMu.Lock()
	defer s.cfgMu.Unlock()
	if !s.cfg.Remove(ref) {
		return fmt.Errorf("account %q not found", ref)
	}
	return s.cfg.Save()
}

// setDefaultAccount updates the default account and persists the config.
func (s *Server) setDefaultAccount(email string) error {
	s.cfgMu.Lock()
	defer s.cfgMu.Unlock()
	acct, err := s.cfg.Find(email)
	if err != nil {
		return err
	}
	s.cfg.DefaultAccount = acct.Email
	return s.cfg.Save()
}

// accountSnapshot returns a copy of the configured accounts.
func (s *Server) accountSnapshot() []config.Account {
	s.cfgMu.RLock()
	defer s.cfgMu.RUnlock()
	return append([]config.Account(nil), s.cfg.Accounts...)
}

// defaultAccountRef returns the configured default account reference.
func (s *Server) defaultAccountRef() string {
	s.cfgMu.RLock()
	defer s.cfgMu.RUnlock()
	return s.cfg.DefaultAccount
}

func (s *Server) accountFromQuery(r *http.Request) (*config.Account, error) {
	return s.account(r.URL.Query().Get("account"))
}

type accountInfo struct {
	Name       string `json:"name"`
	Email      string `json:"email"`
	Protocol   string `json:"protocol"`
	AuthMethod string `json:"authMethod"`
	SignedIn   bool   `json:"signedIn"`
	Default    bool   `json:"default"`
}

func (s *Server) handleAccounts(w http.ResponseWriter, r *http.Request) {
	accounts := s.accountSnapshot()
	defaultRef := s.defaultAccountRef()
	infos := make([]accountInfo, 0, len(accounts))
	for i := range accounts {
		a := &accounts[i]
		_, err := auth.LoadToken(a.Key())
		infos = append(infos, accountInfo{
			Name:       a.Name,
			Email:      a.Email,
			Protocol:   a.Protocol,
			AuthMethod: a.AuthMethod,
			SignedIn:   err == nil,
			Default:    strings.EqualFold(a.Email, defaultRef) || strings.EqualFold(a.Name, defaultRef),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"accounts": infos,
		"default":  defaultRef,
	})
}
