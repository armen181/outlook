package server

import (
	"context"
	"net/http"
	"outlookgo/internal/config"
	"outlookgo/internal/graph"
	"time"
)

func (s *Server) handleFolders(w http.ResponseWriter, r *http.Request) {
	acct, err := s.accountFromQuery(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	cachePath := s.mailCachePath(cacheName("folders", acct.Key()))
	ttl := s.cacheTTL()
	if !forceRefresh(r) && ttl > 0 {
		if cached, updated, ok := cacheRead[[]folderInfo](cachePath); ok && time.Since(updated) < ttl {
			writeJSON(w, http.StatusOK, withCacheMeta(map[string]any{"folders": cached}, updated, true, false))
			return
		}
	}
	out, err := s.fetchFolders(r.Context(), acct)
	if err != nil {
		if cached, updated, ok := cacheRead[[]folderInfo](cachePath); ok && len(cached) > 0 {
			writeJSON(w, http.StatusOK, withCacheMeta(map[string]any{"folders": cached}, updated, true, true))
			return
		}
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	if ttl > 0 {
		_ = cacheWrite(cachePath, out)
	}
	writeJSON(w, http.StatusOK, withCacheMeta(map[string]any{"folders": out}, time.Now(), false, false))
}

// forceRefresh reports whether a request explicitly asked to bypass the cache.
func forceRefresh(r *http.Request) bool {
	return r.URL.Query().Get("refresh") == "1"
}

// withCacheMeta adds freshness metadata to a payload without changing its
// shape ("folders"/"messages" keys keep working). cached is true only when the
// data came from disk rather than from the server.
func withCacheMeta(payload map[string]any, syncedAt time.Time, cached, stale bool) map[string]any {
	payload["cached"] = cached
	payload["stale"] = stale
	payload["syncedAt"] = syncedAt
	return payload
}

func (s *Server) fetchFolders(ctx context.Context, acct *config.Account) ([]folderInfo, error) {
	var out []folderInfo
	if isGraph(acct) {
		folders, err := graph.NewClient(*acct).ListFolders(ctx)
		if err != nil {
			return nil, err
		}
		for _, f := range folders {
			out = append(out, folderInfo{ID: f.ID, Name: f.DisplayName, WellKnownName: f.WellKnownName, UnreadCount: f.UnreadItemCount, TotalCount: f.TotalItemCount})
		}
	} else {
		c, err := s.connectIMAP(acct)
		if err != nil {
			return nil, err
		}
		defer c.Close()
		folders, err := c.Folders()
		if err != nil {
			return nil, err
		}
		for _, f := range folders {
			out = append(out, folderInfo{ID: f.Name, Name: f.Name})
		}
	}
	return out, nil
}
