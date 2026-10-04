package server

import (
	"context"
	"fmt"
	"net/http"
	"outlookgo/internal/auth"
	"outlookgo/internal/config"
	"time"
)

func (s *Server) handleAuthDeviceStart(w http.ResponseWriter, r *http.Request) {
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

	dc, sess, err := s.newDeviceSession(r.Context(), acct)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeDeviceStart(w, sess, dc)
}

// newDeviceSession starts a device code flow and registers its session.
func (s *Server) newDeviceSession(ctx context.Context, acct config.Account) (*auth.DeviceCodeChallenge, *authSession, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	dc, err := auth.StartDeviceCode(ctx, acct, s.authScopes(acct))
	if err != nil {
		return nil, nil, err
	}
	expires := time.Now().Add(time.Duration(dc.ExpiresIn) * time.Second)
	if dc.ExpiresIn <= 0 {
		expires = time.Now().Add(15 * time.Minute)
	}
	sess := &authSession{
		id: newAuthID(), kind: "device", account: acct, scope: acct.Email,
		created: time.Now(), expires: expires,
		deviceCode: dc.DeviceCode, userCode: dc.UserCode, verifyURI: dc.VerificationURI,
		verifyURIComplete: dc.VerificationURIComplete,
		state:             "pending",
	}
	s.putAuthSession(sess)

	interval := time.Duration(dc.Interval) * time.Second
	if interval <= 0 {
		interval = 5 * time.Second
	}
	go s.pollDeviceCode(sess.id, acct, dc.DeviceCode, interval, sess.expires)
	return dc, sess, nil
}

func writeDeviceStart(w http.ResponseWriter, sess *authSession, dc *auth.DeviceCodeChallenge) {
	writeJSON(w, http.StatusOK, map[string]any{
		"id":                      sess.id,
		"flow":                    "device",
		"userCode":                dc.UserCode,
		"verificationUri":         dc.VerificationURI,
		"verificationUriComplete": dc.VerificationURIComplete,
		"message":                 dc.Message,
		"expiresIn":               dc.ExpiresIn,
	})
}

// deviceSessionURL is where the browser should go to enter the code.
func deviceSessionURL(sess *authSession) string {
	if sess.verifyURIComplete != "" {
		return sess.verifyURIComplete
	}
	return sess.verifyURI
}

func (s *Server) pollDeviceCode(id string, acct config.Account, deviceCode string, interval time.Duration, deadline time.Time) {
	for time.Now().Before(deadline) {
		time.Sleep(interval)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		_, err := auth.PollDeviceCodeOnce(ctx, acct, deviceCode)
		cancel()
		switch {
		case err == nil:
			s.setAuthSessionState(id, "complete", "")
			return
		case isErr(err, auth.ErrAuthorizationPending):
			continue
		case isErr(err, auth.ErrSlowDown):
			interval += 5 * time.Second
			continue
		default:
			s.setAuthSessionState(id, "error", err.Error())
			return
		}
	}
	s.setAuthSessionState(id, "error", "device code expired")
}

func (s *Server) handleAuthDeviceStatus(w http.ResponseWriter, r *http.Request) {
	s.reapAuthSessions()
	snap := s.authSessionStatus(r.URL.Query().Get("id"))
	if !snap.ok {
		writeErr(w, http.StatusNotFound, fmt.Errorf("unknown login session"))
		return
	}
	writeJSON(w, http.StatusOK, deviceStatusPayload(snap))
}

// deviceStatusPayload renders a status snapshot as JSON.
func deviceStatusPayload(snap authSessionSnapshot) map[string]any {
	resp := map[string]any{"status": snap.state, "email": snap.email, "switched": snap.switched, "flow": snap.flow}
	if snap.errMsg != "" {
		resp["error"] = snap.errMsg
	}
	if snap.userCode != "" {
		resp["userCode"] = snap.userCode
		resp["verificationUri"] = snap.verifyURI
		resp["verificationUriComplete"] = snap.verifyURICompl
	}
	return resp
}
