package server

import (
	"context"
	"outlookgo/internal/config"
	"time"
)

// StartBackground runs the periodic work every host of the app needs (the web
// server and the desktop shell): cache housekeeping and calendar sync.
func (s *Server) StartBackground(ctx context.Context) {
	go func() {
		s.pruneMailCache()
		s.backgroundSync(ctx)
	}()
}

func (s *Server) backgroundSync(ctx context.Context) {
	ticker := time.NewTicker(s.syncInterval)
	defer ticker.Stop()
	s.syncAllCalendars(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.syncAllCalendars(ctx)
		}
	}
}

func (s *Server) syncAllCalendars(ctx context.Context) {
	accounts := s.accountSnapshot()
	for i := range accounts {
		a := &accounts[i]
		if !isGraph(a) {
			continue
		}
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		// Match the window the UI loads (the visible month plus margins) so the
		// calendar opens from cache instead of waiting for a fetch.
		now := time.Now()
		from := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.Local).AddDate(0, 0, -7)
		_, _, _ = s.fetchCalendarRange(ctx, a, from, from.AddDate(0, 2, 7))
		cancel()
	}
}

func (s *Server) markSynced(acct *config.Account, t time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastSync[acct.Key()] = t
}
