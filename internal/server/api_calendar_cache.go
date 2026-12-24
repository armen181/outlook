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

// calendarCache is everything stored about an account's calendar. Coverage is
// tracked per calendar month, so the reminder watcher (minutes), the calendar
// view (weeks) and AI agents (any range) share it without overwriting each
// other.
type calendarCache struct {
	Updated time.Time `json:"updated"` // last successful fetch of any month
	// Months maps "2026-02" to when that month was fetched.
	Months map[string]time.Time `json:"months"`
	Events []calendarEventDTO   `json:"events"`
}

// maxCachedMonths bounds the file: the months fetched longest ago go first.
const maxCachedMonths = 18

const monthKey = "2006-01"

func monthStart(t time.Time) time.Time {
	t = t.In(time.Local)
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.Local)
}

// wholeMonths widens a range to full calendar months.
func wholeMonths(from, to time.Time) (time.Time, time.Time) {
	end := monthStart(to)
	if end.Before(to) {
		end = end.AddDate(0, 1, 0)
	}
	return monthStart(from), end
}

// status reports whether every month of the range is stored, and whether all of
// them were fetched within ttl.
func (c *calendarCache) status(from, to time.Time, ttl time.Duration) (covered, fresh bool) {
	recent := func(t time.Time) bool { return time.Since(t) < ttl }
	fresh = recent(c.Updated)
	start, end := wholeMonths(from, to)
	for m := start; m.Before(end); m = m.AddDate(0, 1, 0) {
		fetched, ok := c.Months[m.Format(monthKey)]
		if !ok {
			return false, recent(c.Updated)
		}
		fresh = fresh && recent(fetched)
	}
	return true, fresh
}

// merge replaces the stored events of the given whole months. An all-day event
// at the edge can be reported for both months: the service counts in UTC.
func (c *calendarCache) merge(start, end time.Time, events []calendarEventDTO, now time.Time) {
	fetched := make(map[string]bool, len(events))
	for _, ev := range events {
		fetched[ev.ID] = true
	}
	kept := make([]calendarEventDTO, 0, len(c.Events)+len(events))
	for _, ev := range c.Events {
		if !fetched[ev.ID] && !ev.overlaps(start, end) {
			kept = append(kept, ev)
		}
	}
	c.Events = append(kept, events...)
	if c.Months == nil {
		c.Months = map[string]time.Time{}
	}
	for m := start; m.Before(end); m = m.AddDate(0, 1, 0) {
		c.Months[m.Format(monthKey)] = now
	}
	c.Updated = now
	for len(c.Months) > maxCachedMonths {
		c.dropOldestMonth()
	}
}

func (c *calendarCache) dropOldestMonth() {
	oldest := ""
	for key, fetched := range c.Months {
		if oldest == "" || fetched.Before(c.Months[oldest]) || (fetched.Equal(c.Months[oldest]) && key < oldest) {
			oldest = key
		}
	}
	delete(c.Months, oldest)
	start, err := time.ParseInLocation(monthKey, oldest, time.Local)
	if err != nil {
		return
	}
	kept := c.Events[:0]
	for _, ev := range c.Events {
		if !ev.overlaps(start, start.AddDate(0, 1, 0)) {
			kept = append(kept, ev)
		}
	}
	c.Events = kept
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
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return config.WriteFileAtomic(p, data)
}

// shortRange is how long a range may be to be fetched as it is while the cache
// is switched off: a reminder check looks a few minutes ahead, every minute.
const shortRange = 7 * 24 * time.Hour

// fetchCalendarRange loads the whole months around a range from the server,
// stores them and returns the events of the range.
func (s *Server) fetchCalendarRange(ctx context.Context, acct *config.Account, from, to time.Time) ([]calendarEventDTO, time.Time, error) {
	start, end := wholeMonths(from, to)
	short := s.cacheTTL() <= 0 && to.Sub(from) < shortRange
	if short { // a day more on each side: all-day events are kept in UTC
		start, end = from.AddDate(0, 0, -1), to.AddDate(0, 0, 1)
	}
	events, err := graph.NewClient(*acct).CalendarSummaries(ctx, start, end, 250)
	if err != nil {
		return nil, time.Time{}, err
	}
	dtos := make([]calendarEventDTO, 0, len(events))
	for i := range events {
		dtos = append(dtos, eventDTO(events[i], acct.Email))
	}
	now := time.Now()
	if short {
		return filterEventsByRange(dtos, from, to), now, nil
	}

	s.calFileMu.Lock()
	cache, err := s.loadCalendarCache(acct.Key())
	if err != nil {
		cache = &calendarCache{}
	}
	cache.merge(start, end, dtos, now)
	_ = s.saveCalendarCache(acct.Key(), cache)
	s.calFileMu.Unlock()

	s.markSynced(acct, now)
	return filterEventsByRange(dtos, from, to), now, nil
}

// calendarEvents returns a range from the cache while it is fresh, and from the
// server otherwise.
func (s *Server) calendarEvents(ctx context.Context, acct *config.Account, from, to time.Time) ([]calendarEventDTO, error) {
	if ttl := s.cacheTTL(); ttl > 0 {
		if cache, err := s.loadCalendarCache(acct.Key()); err == nil {
			if covered, fresh := cache.status(from, to, ttl); covered && fresh {
				return filterEventsByRange(cache.Events, from, to), nil
			}
		}
	}
	events, _, err := s.fetchCalendarRange(ctx, acct, from, to)
	return events, err
}

// editCachedEvents applies a change the user just made to the stored calendar,
// so it is visible at once. The months are marked out of date: the next view
// confirms them with the server (other occurrences may have changed as well).
func (s *Server) editCachedEvents(acct *config.Account, edit func([]calendarEventDTO) []calendarEventDTO) {
	s.calFileMu.Lock()
	defer s.calFileMu.Unlock()
	cache, err := s.loadCalendarCache(acct.Key())
	if err != nil {
		return
	}
	cache.Events = edit(cache.Events)
	for key := range cache.Months {
		cache.Months[key] = time.Time{}
	}
	_ = s.saveCalendarCache(acct.Key(), cache)
}

func withoutEvent(events []calendarEventDTO, id string) []calendarEventDTO {
	kept := make([]calendarEventDTO, 0, len(events)+1)
	for _, ev := range events {
		if ev.ID != id {
			kept = append(kept, ev)
		}
	}
	return kept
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
		_, _, _ = s.fetchCalendarRange(ctx, acct, from, to)
	}()
}

// calendarRefreshing reports whether a background refresh is running.
func (s *Server) calendarRefreshing(key string) bool {
	s.calMu.Lock()
	defer s.calMu.Unlock()
	return s.calRefreshing[key]
}
