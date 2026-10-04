package server

import (
	"context"
	"fmt"
	"net/http"
	"outlookgo/internal/auth"
	"outlookgo/internal/config"
	"outlookgo/internal/imapmail"
	"strings"
	"time"
)

type imapLoginRequest struct {
	Email    string `json:"email"`
	Name     string `json:"name"`
	Username string `json:"username"`
	Password string `json:"password"`
	IMAPHost string `json:"imapHost"`
	IMAPPort int    `json:"imapPort"`
	SMTPHost string `json:"smtpHost"`
	SMTPPort int    `json:"smtpPort"`
	StartTLS bool   `json:"starttls"`
	Implicit bool   `json:"implicitTls"`
	Provider string `json:"provider"`
}

func (s *Server) handleAuthIMAP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, fmt.Errorf("POST required"))
		return
	}
	var req imapLoginRequest
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	email := strings.TrimSpace(strings.ToLower(req.Email))
	if email == "" || !strings.Contains(email, "@") {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("a valid email address is required"))
		return
	}
	if req.Password == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("password is required"))
		return
	}
	if req.IMAPHost == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("IMAP host is required"))
		return
	}
	if req.IMAPPort == 0 {
		req.IMAPPort = 993
	}
	if req.SMTPHost == "" {
		req.SMTPHost = req.IMAPHost
	}
	if req.SMTPPort == 0 {
		req.SMTPPort = 587
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = email
	}
	acct := config.Account{
		Name: name, Email: email,
		Protocol: config.ProtocolIMAP, AuthMethod: config.AuthPassword,
		Username: strings.TrimSpace(req.Username),
		IMAPHost: req.IMAPHost, IMAPPort: req.IMAPPort,
		SMTPHost: req.SMTPHost, SMTPPort: req.SMTPPort,
		StartTLS: req.StartTLS, SMTPImplicitTLS: req.Implicit,
	}

	// Validate the credentials with a real connection before saving.
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	secret := imapmail.Secret{Password: req.Password}
	if err := validateIMAP(ctx, acct, secret); err != nil {
		writeErr(w, http.StatusBadGateway, fmt.Errorf("IMAP sign-in failed: %w", err))
		return
	}
	if err := auth.SaveToken(acct.Key(), &auth.Token{Password: req.Password}); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if err := s.addAccount(acct); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "email": acct.Email})
}

// validateIMAP connects and loads folders to prove the credentials work.
func validateIMAP(ctx context.Context, acct config.Account, secret imapmail.Secret) error {
	done := make(chan error, 1)
	go func() {
		c, err := imapmail.Connect(acct, secret)
		if err != nil {
			done <- err
			return
		}
		defer c.Close()
		_, err = c.Folders()
		done <- err
	}()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Server) handleAuthProviders(w http.ResponseWriter, r *http.Request) {
	providers := map[string]imapmail.Provider{}
	for name, p := range imapmail.Providers {
		providers[name] = p
	}
	writeJSON(w, http.StatusOK, map[string]any{"providers": providers})
}
