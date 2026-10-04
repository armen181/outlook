package server

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"outlookgo/internal/auth"
	"strconv"
	"time"
)

func (s *Server) handleAuthPKCEStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, fmt.Errorf("POST required"))
		return
	}
	var req loginRequest
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	acct, err := req.account()
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.applyDefaultClient(&acct)
	// Microsoft's own app identities register no loopback redirect, so a
	// browser callback can never complete: use the device code flow instead.
	if !auth.SupportsLoopbackRedirect(acct.ClientID) {
		dc, sess, err := s.newDeviceSession(r.Context(), acct)
		if err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		writeDeviceStart(w, sess, dc)
		return
	}
	// The redirect must come back to this server. Entra accepts only the
	// loopback root path (http://localhost:<port>/) for public clients.
	_, portStr, err := net.SplitHostPort(r.Host)
	if err != nil || portStr == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("the app must be reached on a loopback port for browser sign-in"))
		return
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port <= 0 {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("the app must be reached on a loopback port for browser sign-in"))
		return
	}
	redirectURI := auth.DefaultLoopbackRedirect(port)

	session, err := auth.NewPKCESession()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if err := s.addAccount(acct); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	authURL := session.AuthorizeURL(acct, s.authScopes(acct), redirectURI)
	sess := &authSession{
		id: newAuthID(), kind: "pkce", account: acct, scope: acct.Email,
		created: time.Now(), expires: time.Now().Add(10 * time.Minute),
		pkce: session, redirectURI: redirectURI, authURL: authURL, state: "pending",
	}
	s.putAuthSession(sess)

	writeJSON(w, http.StatusOK, map[string]any{
		"id":       sess.id,
		"authUrl":  authURL,
		"redirect": redirectURI,
	})
}

// handlePKCECallback completes a browser sign-in that redirected back to "/".
// Returns false when the request does not belong to a pending session.
func (s *Server) handlePKCECallback(w http.ResponseWriter, r *http.Request) bool {
	state := r.URL.Query().Get("state")
	sess := s.getAuthSession("state:" + state)
	if sess == nil || sess.kind != "pkce" {
		return false
	}
	if errParam := r.URL.Query().Get("error"); errParam != "" {
		desc := r.URL.Query().Get("error_description")
		// Tenant says "Approval required" for this app identity: switch to the
		// Outlook Mobile client (already approved in most organizations) and
		// send the browser straight back to sign-in.
		// The app identity has no loopback redirect registered: switch this
		// session to the device code flow and send the browser to the code page.
		if auth.IsRedirectMismatch(fmt.Errorf("%s: %s", errParam, desc)) && s.convertToDeviceFlow(r.Context(), sess) {
			log.Printf("sign-in: %s has no loopback redirect; continuing with the device code flow", sess.account.Email)
			http.Redirect(w, r, deviceSessionURL(sess), http.StatusFound)
			return true
		}
		if auth.IsConsentError(fmt.Errorf("%s: %s", errParam, desc)) && s.switchToFallbackClient(sess) {
			log.Printf("sign-in: tenant requires approval for the current app; retrying with the Outlook Mobile client")
			http.Redirect(w, r, sess.authURL, http.StatusFound)
			return true
		}
		s.setAuthSessionState(sess.id, "error", fmt.Sprintf("%s: %s", errParam, desc))
		http.Redirect(w, r, "/?login=error", http.StatusFound)
		return true
	}
	code := r.URL.Query().Get("code")
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if _, err := auth.ExchangePKCECode(ctx, sess.account, s.authScopes(sess.account), sess.pkce, code, sess.redirectURI, state); err != nil {
		s.setAuthSessionState(sess.id, "error", err.Error())
		http.Redirect(w, r, "/?login=error", http.StatusFound)
		return true
	}
	s.rememberFallbackClient(sess)
	s.setAuthSessionState(sess.id, "complete", "")
	http.Redirect(w, r, "/?login=complete", http.StatusFound)
	return true
}
