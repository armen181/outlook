package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"outlookgo/internal/config"
)

// handleSettings serves GET (effective settings) and PUT (replace settings).
func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"settings": s.settingsSnapshot()})

	case http.MethodPut, http.MethodPost:
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(body, &raw); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		s.cfgMu.Lock()
		// Partial payloads merge over the current settings.
		old := s.cfg.EffectiveSettings()
		incoming := old
		incoming.ApplyJSON(raw)
		// Enabling AI access without a token mints one.
		if genErr := ensureMCPToken(&incoming); genErr != nil {
			err = genErr
		} else {
			err = s.cfg.SetSettings(incoming)
		}
		if err == nil {
			err = s.cfg.Save()
		}
		saved := s.cfg.EffectiveSettings()
		s.cfgMu.Unlock()
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		if s.settingsHook != nil {
			s.settingsHook(old, saved)
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "settings": saved})

	default:
		writeErr(w, http.StatusMethodNotAllowed, fmt.Errorf("GET or PUT required"))
	}
}

func (s *Server) settingsSnapshot() config.Settings {
	s.cfgMu.RLock()
	defer s.cfgMu.RUnlock()
	return s.cfg.EffectiveSettings()
}
