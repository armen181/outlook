package server

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"outlookgo/internal/config"
	"outlookgo/internal/graph"
	"outlookgo/internal/imapmail"
)

// messageSummary is the list-view shape shared by Graph and IMAP.
type messageSummary struct {
	ID             string `json:"id"`
	Subject        string `json:"subject"`
	From           string `json:"from"`
	FromName       string `json:"fromName"`
	Date           string `json:"date"`
	Read           bool   `json:"read"`
	HasAttachments bool   `json:"hasAttachments"`
	Preview        string `json:"preview"`
}

// attachmentInfo describes an attachment for the UI.
type attachmentInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	ContentType string `json:"contentType"`
	Size        int64  `json:"size"`
}

// messageDetail is the reading-pane shape.
type messageDetail struct {
	Cached      bool             `json:"cached,omitempty"`
	Stale       bool             `json:"stale,omitempty"`
	ID          string           `json:"id"`
	Subject     string           `json:"subject"`
	From        string           `json:"from"`
	To          string           `json:"to"`
	Cc          string           `json:"cc"`
	Date        string           `json:"date"`
	Read        bool             `json:"read"`
	Text        string           `json:"text"`
	HTML        string           `json:"html"`
	WebLink     string           `json:"webLink"`
	Attachments []attachmentInfo `json:"attachments"`
}

// --- folders ---

type folderInfo struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	WellKnownName string `json:"wellKnownName,omitempty"`
	UnreadCount   int    `json:"unreadCount"`
	TotalCount    int    `json:"totalCount"`
}

// --- messages list ---

func (s *Server) handleMessages(w http.ResponseWriter, r *http.Request) {
	acct, err := s.accountFromQuery(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	q := r.URL.Query()
	folder := q.Get("folder")
	if folder == "" {
		folder = "inbox"
	}
	top, _ := strconv.Atoi(q.Get("top"))
	if top <= 0 {
		top = 50
	}
	unread := q.Get("unread") == "1"
	search := strings.TrimSpace(q.Get("search"))
	cursor := strings.TrimSpace(q.Get("cursor"))

	// Searches are never cached (results depend on the query, not the folder).
	var cachePath, nextPath string
	ttl := s.cacheTTL()
	if search == "" && ttl > 0 {
		key := []string{"messages", acct.Key(), folder, strconv.FormatBool(unread), strconv.Itoa(top)}
		if cursor != "" {
			key = append(key, "cursor", cursor)
		}
		cachePath = s.mailCachePath(cacheName(key...))
		nextPath = strings.TrimSuffix(cachePath, ".json") + "-next.json"
		if !forceRefresh(r) {
			if cached, updated, ok := cacheRead[[]messageSummary](cachePath); ok && time.Since(updated) < ttl {
				next, _, _ := cacheRead[string](nextPath)
				writeJSON(w, http.StatusOK, withCacheMeta(map[string]any{"messages": cached, "next": next}, updated, true, false))
				return
			}
		}
	}
	out, next, err := s.fetchMessages(r.Context(), acct, folder, search, top, unread, cursor)
	if err != nil {
		if cachePath != "" {
			if cached, updated, ok := cacheRead[[]messageSummary](cachePath); ok && len(cached) > 0 {
				next, _, _ := cacheRead[string](nextPath)
				writeJSON(w, http.StatusOK, withCacheMeta(map[string]any{"messages": cached, "next": next}, updated, true, true))
				return
			}
		}
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	if cachePath != "" {
		_ = cacheWrite(cachePath, out)
		_ = cacheWrite(nextPath, next)
	}
	writeJSON(w, http.StatusOK, withCacheMeta(map[string]any{"messages": out, "next": next}, time.Now(), false, false))
}

func (s *Server) fetchMessages(ctx context.Context, acct *config.Account, folder, search string, top int, unread bool, cursor string) ([]messageSummary, string, error) {
	var out []messageSummary
	if isGraph(acct) {
		client := graph.NewClient(*acct)
		var msgs []graph.Message
		var next string
		var err error
		switch {
		case cursor != "":
			msgs, next, err = client.FetchMessagesPage(ctx, cursor)
		case search != "":
			if strings.EqualFold(folder, "inbox") {
				msgs, err = client.SearchMessages(ctx, search, top)
			} else {
				msgs, err = client.ListMessages(ctx, graph.ListOptions{Folder: folder, Top: top, Search: search})
			}
		default:
			msgs, next, err = client.ListMessagesPage(ctx, graph.ListOptions{Folder: folder, Top: top, UnreadOnly: unread})
		}
		if err != nil {
			return nil, "", err
		}
		for _, m := range msgs {
			out = append(out, graphSummary(m))
		}
		return out, next, nil
	}

	// IMAP: the cursor carries an offset into the folder.
	offset := 0
	if strings.HasPrefix(cursor, "off:") {
		offset, _ = strconv.Atoi(strings.TrimPrefix(cursor, "off:"))
	}
	c, err := s.connectIMAP(acct)
	if err != nil {
		return nil, "", err
	}
	defer c.Close()
	mbox := imapFolder(folder)
	var msgs []imapmail.MessageSummary
	if search != "" {
		msgs, err = c.Search(mbox, search, offset+top)
	} else {
		msgs, err = c.List(mbox, offset+top)
	}
	if err != nil {
		return nil, "", err
	}
	if offset > len(msgs) {
		offset = len(msgs)
	}
	window := msgs[offset:]
	next := ""
	if len(window) == top {
		next = "off:" + strconv.Itoa(offset+top)
	}
	for _, m := range window {
		out = append(out, imapSummary(m, unread))
	}
	return out, next, nil
}

func graphSummary(m graph.Message) messageSummary {
	read := m.IsRead != nil && *m.IsRead
	hasAtt := m.HasAttachments != nil && *m.HasAttachments
	sum := messageSummary{
		ID:             m.ID,
		Subject:        m.Subject,
		Date:           m.ReceivedDateTime,
		Read:           read,
		HasAttachments: hasAtt,
		Preview:        m.BodyPreview,
	}
	if m.From != nil {
		sum.From = m.From.EmailAddress.Address
		sum.FromName = m.From.EmailAddress.Name
	}
	return sum
}

func imapSummary(m imapmail.MessageSummary, unreadOnly bool) messageSummary {
	read := false
	for _, f := range m.Flags {
		if f == "\\Seen" {
			read = true
		}
	}
	if unreadOnly && read {
		read = false
	}
	return messageSummary{
		ID:      strconv.FormatUint(uint64(m.UID), 10),
		Subject: m.Subject,
		From:    m.From,
		Date:    m.Date.Format("2006-01-02T15:04:05Z07:00"),
		Read:    read,
	}
}

// --- message detail ---

// --- actions ---

// --- send / reply / forward ---

// --- attachments ---
