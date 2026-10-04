package server

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"outlookgo/internal/auth"
	"strings"
	"time"
)

// handleAuthAppStart begins a sign-in that mimics the Outlook Android app: the
// authorization request is made with the app's own registered msauth://
// redirect, which the desktop shell's web view intercepts.
func (s *Server) handleAuthAppStart(w http.ResponseWriter, r *http.Request) {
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
	if err := s.addAccount(acct); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}

	session, err := auth.NewPKCESession()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	redirect := auth.AndroidAppRedirect
	if env := os.Getenv("OUTLOOKGO_APP_REDIRECT"); env != "" {
		redirect = env
	}
	sess := &authSession{
		id: newAuthID(), kind: "app", account: acct, scope: acct.Email,
		created: time.Now(), expires: time.Now().Add(15 * time.Minute),
		pkce: session, redirectURI: redirect,
		authURL: session.AuthorizeURL(acct, s.authScopes(acct), redirect),
		state:   "pending",
	}
	s.putAuthSession(sess)

	writeJSON(w, http.StatusOK, map[string]any{
		"id":      sess.id,
		"flow":    "app",
		"authUrl": sess.authURL,
	})
}

type captureRequest struct {
	URL string `json:"url"`
}

// handleAuthCapture finishes an app sign-in: the shell (or the user) hands over
// the msauth:// redirect URL containing the authorization code.
func (s *Server) handleAuthCapture(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, fmt.Errorf("POST required"))
		return
	}
	var req captureRequest
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	target, err := url.Parse(strings.TrimSpace(req.URL))
	if err != nil || !auth.IsAppRedirect(req.URL) {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("that does not look like an app sign-in redirect (expected %s…)", auth.AppRedirectScheme))
		return
	}
	values := target.Query()
	if values.Get("state") == "" && target.Fragment != "" {
		values, _ = url.ParseQuery(target.Fragment)
	}
	state := values.Get("state")
	sess := s.getAuthSession("state:" + state)
	if sess == nil {
		writeErr(w, http.StatusNotFound, fmt.Errorf("no sign-in is waiting for that redirect"))
		return
	}
	if sess.kind != "app" && sess.kind != "pkce" {
		writeErr(w, http.StatusConflict, fmt.Errorf("this sign-in does not use a redirect"))
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	if errParam := values.Get("error"); errParam != "" {
		desc := values.Get("error_description")
		combined := fmt.Errorf("%s: %s", errParam, desc)
		// The identity has no such redirect registered: continue with a code.
		if auth.IsRedirectMismatch(combined) && s.convertToDeviceFlow(ctx, sess) {
			log.Printf("sign-in: app redirect rejected; continuing with the device code flow")
			writeJSON(w, http.StatusOK, deviceStatusPayload(s.authSessionStatus(sess.id)))
			return
		}
		s.setAuthSessionState(sess.id, "error", combined.Error())
		writeJSON(w, http.StatusOK, deviceStatusPayload(s.authSessionStatus(sess.id)))
		return
	}

	code := values.Get("code")
	if code == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("the redirect contained no authorization code"))
		return
	}
	if _, err := auth.ExchangePKCECode(ctx, sess.account, s.authScopes(sess.account), sess.pkce, code, sess.redirectURI, state); err != nil {
		if auth.IsRedirectMismatch(err) && s.convertToDeviceFlow(ctx, sess) {
			writeJSON(w, http.StatusOK, deviceStatusPayload(s.authSessionStatus(sess.id)))
			return
		}
		s.setAuthSessionState(sess.id, "error", err.Error())
		writeJSON(w, http.StatusOK, deviceStatusPayload(s.authSessionStatus(sess.id)))
		return
	}
	s.rememberFallbackClient(sess)
	s.setAuthSessionState(sess.id, "complete", "")
	writeJSON(w, http.StatusOK, deviceStatusPayload(s.authSessionStatus(sess.id)))
}
