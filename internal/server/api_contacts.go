package server

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"time"

	"outlookgo/internal/config"
	"outlookgo/internal/graph"
)

// Contact suggestions for the compose window. The address book is built from
// the user's own recent mail (inbox + sent items), which needs no extra OAuth
// scopes beyond the mail ones the account already has, and it works offline
// from the cache.

type contactSuggestion struct {
	Name    string `json:"name,omitempty"`
	Address string `json:"address"`
	Count   int    `json:"count,omitempty"`
}

type addressBook struct {
	Updated time.Time           `json:"updated"`
	Entries []contactSuggestion `json:"entries"`
}

// addressBookTTL is how long the address book is used before it is rebuilt from
// the latest 400 messages.
const addressBookTTL = 12 * time.Hour

func (s *Server) handleContactSuggest(w http.ResponseWriter, r *http.Request) {
	acct, err := s.accountFromQuery(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	query := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	if len(query) < 2 || !isGraph(acct) {
		writeJSON(w, http.StatusOK, map[string]any{"suggestions": []contactSuggestion{}})
		return
	}

	path := s.mailCachePath(cacheName("contacts", acct.Key()))
	book, updated, ok := cacheRead[[]contactSuggestion](path)
	if !ok || len(book) == 0 {
		book, err = s.buildAddressBook(r.Context(), acct)
		if err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		_ = cacheWrite(path, book)
	} else if time.Since(updated) > addressBookTTL {
		// Serve what we have, refresh behind the scenes.
		s.refreshAddressBookAsync(acct)
	}

	writeJSON(w, http.StatusOK, map[string]any{"suggestions": rankContacts(book, acct.Email, query)})
}

func (s *Server) refreshAddressBookAsync(acct *config.Account) {
	key := "contacts:" + acct.Key()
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
		if book, err := s.buildAddressBook(ctx, acct); err == nil {
			_ = cacheWrite(s.mailCachePath(cacheName("contacts", acct.Key())), book)
		}
	}()
}

// buildAddressBook collects the people the user corresponds with.
func (s *Server) buildAddressBook(ctx context.Context, acct *config.Account) ([]contactSuggestion, error) {
	client := graph.NewClient(*acct)
	type entry struct {
		name string
		n    int
		last time.Time
	}
	seen := map[string]*entry{}

	add := func(list []graph.Recipient, when time.Time) {
		for i := range list {
			addr := strings.TrimSpace(list[i].EmailAddress.Address)
			if addr == "" {
				continue
			}
			key := strings.ToLower(addr)
			e := seen[key]
			if e == nil {
				e = &entry{}
				seen[key] = e
			}
			e.n++
			if e.name == "" {
				e.name = strings.TrimSpace(list[i].EmailAddress.Name)
			}
			if when.After(e.last) {
				e.last = when
			}
		}
	}

	for _, folder := range []string{"inbox", "sentitems"} {
		msgs, _, err := client.ListMessagesPage(ctx, graph.ListOptions{
			Folder: folder, Top: 200, Select: "from,toRecipients,ccRecipients,receivedDateTime",
		})
		if err != nil {
			return nil, err
		}
		for i := range msgs {
			when, _ := time.Parse(time.RFC3339, msgs[i].ReceivedDateTime)
			if msgs[i].From != nil {
				add([]graph.Recipient{*msgs[i].From}, when)
			}
			add(msgs[i].ToRecipients, when)
			add(msgs[i].CcRecipients, when)
		}
	}

	self := strings.ToLower(acct.Email)
	out := make([]contactSuggestion, 0, len(seen))
	for addr, e := range seen {
		if addr == self || strings.Contains(addr, "no-reply") || strings.Contains(addr, "noreply") {
			continue
		}
		out = append(out, contactSuggestion{Name: e.name, Address: addr, Count: e.n})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Address < out[j].Address
	})
	return out, nil
}

// rankContacts filters the address book for a typed prefix, best matches first.
func rankContacts(book []contactSuggestion, self, query string) []contactSuggestion {
	self = strings.ToLower(self)
	type scored struct {
		c     contactSuggestion
		score int
	}
	var hits []scored
	for _, c := range book {
		addr := strings.ToLower(c.Address)
		name := strings.ToLower(c.Name)
		if addr == self {
			continue
		}
		score := -1
		switch {
		case strings.HasPrefix(addr, query), strings.HasPrefix(name, query):
			score = 0
		case strings.HasPrefix(localPart(addr), query):
			score = 1
		case strings.Contains(addr, query) || strings.Contains(name, query):
			score = 2
		}
		if score < 0 {
			continue
		}
		hits = append(hits, scored{c: c, score: score})
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score < hits[j].score
		}
		if hits[i].c.Count != hits[j].c.Count {
			return hits[i].c.Count > hits[j].c.Count
		}
		return hits[i].c.Address < hits[j].c.Address
	})
	out := make([]contactSuggestion, 0, 8)
	for _, h := range hits {
		out = append(out, h.c)
		if len(out) == 8 {
			break
		}
	}
	return out
}

func localPart(address string) string {
	if i := strings.Index(address, "@"); i > 0 {
		return address[:i]
	}
	return address
}
