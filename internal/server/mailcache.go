package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"outlookgo/internal/config"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Mail caching keeps folder lists, message lists and opened message bodies on
// disk so the UI does not hit Microsoft on every switch. Entries have a
// freshness window (settings.mail.cacheMinutes); when it has passed the data is
// refetched, and when the network fails the last copy is served instead.
//
// File names are <kind>-<account hash>[-<key hash>].json, all inside the
// server's cache directory. Hashes keep them short and free of addresses.

type cacheEnvelope[T any] struct {
	Updated time.Time `json:"updated"`
	Data    T         `json:"data"`
}

// cacheName builds the file name (without extension) for an entry of an
// account. Keys are hashed as they are: Graph ids are case-sensitive.
func cacheName(kind, accountKey string, key ...string) string {
	name := cachePrefix(kind, accountKey)
	if len(key) == 0 {
		return name
	}
	return name + "-" + shortHash(strings.Join(key, "\x00"), 16)
}

func cachePrefix(kind, accountKey string) string {
	return kind + "-" + shortHash(strings.ToLower(accountKey), 6)
}

func shortHash(s string, size int) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:size])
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
	raw, err := json.Marshal(cacheEnvelope[T]{Updated: time.Now(), Data: data})
	if err != nil {
		return err
	}
	return config.WriteFileAtomic(path, raw)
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

// invalidateMessageLists drops the message lists and folder counters of an
// account: read flags, moves, deletes and sends change both.
func (s *Server) invalidateMessageLists(accountKey string) {
	s.listMu.Lock()
	defer s.listMu.Unlock()
	s.listChanges++
	s.removeCached(cachePrefix("messages", accountKey) + "-*.json")
	s.removeCached(cachePrefix("folders", accountKey) + ".json")
}

// listVersion is taken before a listing is requested, for storeList.
func (s *Server) listVersion() int {
	s.listMu.Lock()
	defer s.listMu.Unlock()
	return s.listChanges
}

// storeList caches a listing unless messages were changed since it was
// requested: it would bring back what the user just deleted.
func storeList[T any](s *Server, path string, version int, data T) {
	s.listMu.Lock()
	defer s.listMu.Unlock()
	if s.listChanges == version {
		_ = cacheWrite(path, data)
	}
}

func (s *Server) removeCached(pattern string) {
	if s.cacheDir == "" {
		return
	}
	matches, _ := filepath.Glob(filepath.Join(s.cacheDir, pattern))
	for _, m := range matches {
		_ = os.Remove(m)
	}
}

// bodyKind names the cached message bodies. The number changes with the shape
// or meaning of what is stored.
const bodyKind = "msgv4"

// bodyCacheName is the cache key for an opened message body.
func bodyCacheName(accountKey, id string) string {
	return cacheName(bodyKind, accountKey, id)
}

// invalidateMessages drops cached bodies for specific messages.
func (s *Server) invalidateMessages(accountKey string, ids ...string) {
	for _, id := range ids {
		if p := s.mailCachePath(bodyCacheName(accountKey, id)); p != "" {
			_ = os.Remove(p)
		}
	}
}

// purgeAccountCache removes everything stored for an account (sign-out).
func (s *Server) purgeAccountCache(accountKey string) {
	s.removeCached("*-" + shortHash(strings.ToLower(accountKey), 6) + "*.json")
	if p := s.calendarCachePath(accountKey); p != "" {
		_ = os.Remove(p)
	}
}

// PurgeAccountCache is purgeAccountCache for callers without a running server
// (the CLI's logout command).
func PurgeAccountCache(cfg *config.Config, accountKey string) {
	New(cfg).purgeAccountCache(accountKey)
}

// listMaxAge is how long listings that were not refreshed stay available for
// offline use before they are deleted.
const listMaxAge = 30 * 24 * time.Hour

var cacheFileName = regexp.MustCompile(
	`^(?:(folders|messages|contacts|` + bodyKind + `)-[0-9a-f]{12}(?:-[0-9a-f]{32})?|(calendar)-.+)\.json$`)

// pruneMailCache removes expired entries, files written by earlier versions
// (their names are never looked up again) and leftovers of interrupted writes.
func (s *Server) pruneMailCache() {
	if s.cacheDir == "" {
		return
	}
	entries, err := os.ReadDir(s.cacheDir)
	if err != nil {
		return
	}
	bodyMaxAge := s.bodyTTL()
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || info.IsDir() {
			continue
		}
		age := time.Since(info.ModTime())
		m := cacheFileName.FindStringSubmatch(e.Name())
		switch {
		case m == nil && strings.HasSuffix(e.Name(), ".tmp") && age < time.Hour:
			continue // may still be written by another process
		case m != nil && m[1] == bodyKind && age < bodyMaxAge:
			continue
		case m != nil && m[1] != bodyKind && age < listMaxAge:
			continue
		}
		_ = os.Remove(filepath.Join(s.cacheDir, e.Name()))
	}
}
