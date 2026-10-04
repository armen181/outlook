package server

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"outlookgo/internal/config"
	"outlookgo/internal/graph"
	"path/filepath"
	"time"
)

type calendarCache struct {
	Updated time.Time          `json:"updated"`
	From    time.Time          `json:"from"`
	To      time.Time          `json:"to"`
	Events  []calendarEventDTO `json:"events"`
}

func (s *Server) calendarCachePath(key string) string {
	if s.cacheDir == "" {
		return ""
	}
	return filepath.Join(s.cacheDir, "calendar-"+key+".json")
}

func (s *Server) loadCalendarCache(key string) (*calendarCache, error) {
	p := s.calendarCachePath(key)
	if p == "" {
		return nil, fmt.Errorf("no cache directory")
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var c calendarCache
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

func (s *Server) saveCalendarCache(key string, c *calendarCache) error {
	p := s.calendarCachePath(key)
	if p == "" {
		return fmt.Errorf("no cache directory")
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func (s *Server) fetchCalendarRange(ctx context.Context, acct *config.Account, from, to time.Time, persist bool) ([]calendarEventDTO, time.Time, error) {
	events, err := graph.NewClient(*acct).CalendarView(ctx, from, to, 250)
	if err != nil {
		return nil, time.Time{}, err
	}
	dtos := make([]calendarEventDTO, 0, len(events))
	for i := range events {
		dtos = append(dtos, eventDTO(events[i], acct.Email))
	}
	now := time.Now()
	if persist {
		_ = s.saveCalendarCache(acct.Key(), &calendarCache{Updated: now, From: from, To: to, Events: dtos})
		s.markSynced(acct, now)
	}
	return dtos, now, nil
}

// refreshCalendarAsync refetches a range in the background (single flight per
// account) so a stale cache can be served immediately.
func (s *Server) refreshCalendarAsync(acct *config.Account, from, to time.Time) {
	key := acct.Key()
	s.calMu.Lock()
	if s.calRefreshing[key] {
		s.calMu.Unlock()
		return
	}
	s.calRefreshing[key] = true
	s.calMu.Unlock()

	go func() {
		defer func() {
			s.calMu.Lock()
			delete(s.calRefreshing, key)
			s.calMu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		_, _, _ = s.fetchCalendarRange(ctx, acct, from, to, true)
	}()
}
