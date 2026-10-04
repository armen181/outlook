package server

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Mail caching keeps folder lists, message lists and opened message bodies on
// disk so the UI does not hit Microsoft on every switch. Entries have a
// freshness window (settings.mail.cacheMinutes); when it has passed the data is
// refetched, and when the network fails the last copy is served instead.
//
// File names: folders-<account>.json, messages-<account>-<query>.json,
// msg-<account>-<id>.json — all inside the server's cache directory.

type cacheEnvelope[T any] struct {
	Updated time.Time `json:"updated"`
	Data    T         `json:"data"`
}

// cacheName hashes long/awkward components (folder ids, message ids) so file
// names stay short and filesystem-safe.
func cacheName(parts ...string) string {
	out := make([]string, 0, len(parts))
	for i, p := range parts {
		p = strings.ToLower(strings.TrimSpace(p))
		if i == 0 {
			out = append(out, sanitizeCacheKey(p))
			continue
		}
		sum := sha1.Sum([]byte(p))
		out = append(out, hex.EncodeToString(sum[:6])+"-"+sanitizeCacheKey(p))
	}
	return strings.Join(out, "-")
}

func sanitizeCacheKey(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '_':
			b.WriteRune(r)
		case r == '@':
			b.WriteRune('_')
		default:
			b.WriteRune('-')
		}
	}
	return b.String()
}

// mailCachePath returns the on-disk path for a cache file ("" when caching is
// unavailable, e.g. the config dir could not be resolved).
func (s *Server) mailCachePath(name string) string {
	if s.cacheDir == "" {
		return ""
	}
	return filepath.Join(s.cacheDir, name+".json")
}

// cacheRead loads an entry; ok is false when it is missing or unreadable.
func cacheRead[T any](path string) (data T, updated time.Time, ok bool) {
	if path == "" {
		return data, time.Time{}, false
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return data, time.Time{}, false
	}
	var env cacheEnvelope[T]
	if err := json.Unmarshal(raw, &env); err != nil {
		return data, time.Time{}, false
	}
	return env.Data, env.Updated, true
}

func cacheWrite[T any](path string, data T) error {
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	raw, err := json.Marshal(cacheEnvelope[T]{Updated: time.Now(), Data: data})
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// cacheTTL is how long cached listings (mail folders/messages and calendar
// ranges) stay fresh before being refetched.
func (s *Server) cacheTTL() time.Duration {
	mins := s.settingsSnapshot().Mail.CacheMinutes
	if mins <= 0 {
		return 0 // caching disabled: always fetch
	}
	return time.Duration(mins) * time.Minute
}

// bodyTTL is how long opened messages stay on disk for offline reading.
func (s *Server) bodyTTL() time.Duration {
	days := s.settingsSnapshot().Mail.OfflineDays
	if days <= 0 {
		return 0
	}
	return time.Duration(days) * 24 * time.Hour
}

// invalidateMessageLists drops every message list for an account (used after
// actions: read flags, moves, deletes and sends all change those lists).
func (s *Server) invalidateMessageLists(accountKey string) {
	if s.cacheDir == "" {
		return
	}
	matches, _ := filepath.Glob(filepath.Join(s.cacheDir, "messages-"+sanitizeCacheKey(accountKey)+"-*.json"))
	for _, m := range matches {
		_ = os.Remove(m)
	}
}

// bodyCacheName is the cache key for an opened message body. The "v2" prefix
// marks the shape that carries both HTML and plain text.
func bodyCacheName(accountKey, id string) string {
	return cacheName("msgv2", accountKey, id)
}

// invalidateMessages drops cached bodies for specific messages.
func (s *Server) invalidateMessages(accountKey string, ids ...string) {
	for _, id := range ids {
		p := s.mailCachePath(bodyCacheName(accountKey, id))
		if p != "" {
			_ = os.Remove(p)
		}
	}
}

// pruneMailCache removes cache files older than maxAge (called on startup).
func (s *Server) pruneMailCache(maxAge time.Duration) {
	if s.cacheDir == "" || maxAge <= 0 {
		return
	}
	entries, err := os.ReadDir(s.cacheDir)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-maxAge)
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || info.IsDir() {
			continue
		}
		if info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(s.cacheDir, e.Name()))
		}
	}
}
