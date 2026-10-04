package server

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"outlookgo/internal/auth"
	"outlookgo/internal/config"
)

// authSession tracks an in-flight web login (device code or PKCE).
type authSession struct {
	id      string
	kind    string // device | pkce
	account config.Account
	scope   string // email being signed in
	created time.Time
	expires time.Time

	// device flow
	deviceCode        string
	userCode          string
	verifyURI         string
	verifyURIComplete string

	// pkce flow
	pkce        *auth.PKCESession
	redirectURI string
	authURL     string

	// identity fallback (tenant admin-approval errors)
	fallbackTried bool

	state  string // pending | complete | error
	errMsg string
}

func newAuthID() string {
	return newSessionToken()[:16]
}

func (s *Server) putAuthSession(sess *authSession) {
	s.authMu.Lock()
	defer s.authMu.Unlock()
	s.authSessions[sess.id] = sess
	if sess.pkce != nil {
		s.authSessions["state:"+sess.pkce.State] = sess
	}
}

func (s *Server) getAuthSession(id string) *authSession {
	s.authMu.Lock()
	defer s.authMu.Unlock()
	return s.authSessions[id]
}

func (s *Server) setAuthSessionState(id, state, errMsg string) {
	s.authMu.Lock()
	defer s.authMu.Unlock()
	if sess, ok := s.authSessions[id]; ok {
		sess.state = state
		sess.errMsg = errMsg
	}
}

// authSessionSignInURL returns the browser URL a pending session expects the
// user to visit (PKCE authorize URL or device verification page).
func (s *Server) authSessionSignInURL(id string) (string, bool) {
	s.authMu.Lock()
	defer s.authMu.Unlock()
	sess, found := s.authSessions[id]
	if !found {
		return "", false
	}
	if sess.kind == "pkce" && sess.authURL != "" {
		return sess.authURL, true
	}
	if sess.verifyURI != "" {
		return sess.verifyURI, true
	}
	return "", true
}

// authSessionSnapshot is a locked view of a session's mutable fields.
type authSessionSnapshot struct {
	state          string
	errMsg         string
	email          string
	switched       bool
	flow           string
	userCode       string
	verifyURI      string
	verifyURICompl string
	ok             bool
}

// authSessionStatus returns a locked snapshot of a session's mutable fields.
func (s *Server) authSessionStatus(id string) authSessionSnapshot {
	s.authMu.Lock()
	defer s.authMu.Unlock()
	sess, found := s.authSessions[id]
	if !found {
		return authSessionSnapshot{}
	}
	snap := authSessionSnapshot{
		state:    sess.state,
		errMsg:   sess.errMsg,
		email:    sess.account.Email,
		switched: sess.fallbackTried,
		flow:     sess.kind,
		ok:       true,
	}
	if sess.kind == "device" {
		snap.userCode = sess.userCode
		snap.verifyURI = sess.verifyURI
		snap.verifyURICompl = sess.verifyURIComplete
	}
	return snap
}

func (s *Server) reapAuthSessions() {
	s.authMu.Lock()
	defer s.authMu.Unlock()
	now := time.Now()
	for id, sess := range s.authSessions {
		if now.After(sess.expires) {
			delete(s.authSessions, id)
		}
	}
}

type loginRequest struct {
	Email    string `json:"email"`
	Name     string `json:"name"`
	Tenant   string `json:"tenant"`
	Cloud    string `json:"cloud"`
	ClientID string `json:"clientId"`
	Protocol string `json:"protocol"`
}

func (req loginRequest) account() (config.Account, error) {
	email := strings.TrimSpace(strings.ToLower(req.Email))
	if email == "" || !strings.Contains(email, "@") {
		return config.Account{}, fmt.Errorf("a valid email address is required")
	}
	tenant := strings.TrimSpace(req.Tenant)
	if tenant == "" {
		tenant = "common"
	}
	cloud := strings.TrimSpace(req.Cloud)
	if cloud == "" {
		cloud = "public"
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = email
	}
	proto := strings.TrimSpace(req.Protocol)
	if proto == "" {
		proto = config.ProtocolGraph
	}
	return config.Account{
		Name:       name,
		Email:      email,
		Protocol:   proto,
		AuthMethod: config.AuthOAuth,
		Tenant:     tenant,
		Cloud:      cloud,
		ClientID:   strings.TrimSpace(req.ClientID),
	}, nil
}

func (s *Server) authScopes(acct config.Account) []string {
	return auth.ScopesFor(acct)
}

// applyDefaultClient fills in the globally configured sign-in app and API
// resource when the request did not choose them.
func (s *Server) applyDefaultClient(acct *config.Account) {
	auth := s.settingsSnapshot().Auth
	if acct.ClientID == "" && auth.ClientID != "" {
		acct.ClientID = auth.ClientID
	}
	if acct.Resource == "" && auth.Resource != "" {
		acct.Resource = auth.Resource
	}
}

// rememberFallbackClient persists the identity that actually worked, so later
// sign-ins skip the approval wall.
func (s *Server) rememberFallbackClient(sess *authSession) {
	if !sess.fallbackTried {
		return
	}
	sess.account.ClientID = "outlook"
	sess.account.Resource = auth.ResourceOutlook
	if err := s.addAccount(sess.account); err != nil {
		log.Printf("remember sign-in app: %v", err)
	}
}

// switchToFallbackClient re-points a pending PKCE session at the Outlook
// Mobile app identity and registers its new state for the callback.
func (s *Server) switchToFallbackClient(sess *authSession) bool {
	if sess.kind != "pkce" || sess.fallbackTried || sess.pkce == nil {
		return false
	}
	if auth.ResolveClientID(sess.account.ClientID) == auth.ClientOutlook {
		return false
	}
	session, err := auth.NewPKCESession()
	if err != nil {
		return false
	}
	sess.account.ClientID = auth.ClientOutlook
	sess.account.Resource = auth.ResourceOutlook
	sess.pkce = session
	sess.fallbackTried = true
	sess.authURL = session.AuthorizeURL(sess.account, s.authScopes(sess.account), sess.redirectURI)

	s.authMu.Lock()
	for id, other := range s.authSessions {
		if other == sess && strings.HasPrefix(id, "state:") {
			delete(s.authSessions, id)
		}
	}
	s.authSessions["state:"+session.State] = sess
	s.authMu.Unlock()
	return true
}

// convertToDeviceFlow turns a pending PKCE session into a device code session
// (used when the identity has no loopback redirect for the browser).
func (s *Server) convertToDeviceFlow(ctx context.Context, sess *authSession) bool {
	if sess.kind == "device" && sess.deviceCode != "" {
		return true
	}
	if sess.kind != "pkce" && sess.kind != "app" {
		return false
	}
	dc, err := auth.StartDeviceCode(ctx, sess.account, s.authScopes(sess.account))
	if err != nil {
		log.Printf("device code fallback failed: %v", err)
		return false
	}

	s.authMu.Lock()
	for id, other := range s.authSessions {
		if other == sess && strings.HasPrefix(id, "state:") {
			delete(s.authSessions, id)
		}
	}
	sess.kind = "device"
	sess.pkce = nil
	sess.authURL = ""
	sess.deviceCode = dc.DeviceCode
	sess.userCode = dc.UserCode
	sess.verifyURI = dc.VerificationURI
	sess.verifyURIComplete = dc.VerificationURIComplete
	if dc.ExpiresIn > 0 {
		sess.expires = time.Now().Add(time.Duration(dc.ExpiresIn) * time.Second)
	}
	s.authMu.Unlock()

	interval := time.Duration(dc.Interval) * time.Second
	if interval <= 0 {
		interval = 5 * time.Second
	}
	go s.pollDeviceCode(sess.id, sess.account, dc.DeviceCode, interval, sess.expires)
	return true
}

// --- device code ---

// --- browser PKCE ---

// --- app sign-in (Android-style: embedded web view + msauth:// redirect) ---

// --- IMAP sign-in ---

// --- account management ---

// --- open the sign-in page in the system browser ---
