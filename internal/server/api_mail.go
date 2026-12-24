package server

import (
	"cmp"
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
	To             string `json:"to,omitempty"` // names, shortened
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
	Inline      bool   `json:"inline,omitempty"`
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
	ReplyTo     string           `json:"replyTo,omitempty"`
	Attachments []attachmentInfo `json:"attachments"`
	// AttachmentsError tells that the list of attachments is missing.
	AttachmentsError string `json:"attachmentsError,omitempty"`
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

// messagePage is one page of a message list as it is cached.
type messagePage struct {
	Messages []messageSummary `json:"messages"`
	Next     string           `json:"next"`
}

func (p messagePage) payload() map[string]any {
	return map[string]any{"messages": p.Messages, "next": p.Next}
}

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
	var cachePath string
	ttl := s.cacheTTL()
	if search == "" && ttl > 0 {
		key := []string{folder, strconv.FormatBool(unread), strconv.Itoa(top)}
		if cursor != "" {
			key = append(key, "cursor", cursor)
		}
		cachePath = s.mailCachePath(cacheName("messages", acct.Key(), key...))
		if !forceRefresh(r) {
			if cached, updated, ok := cacheRead[messagePage](cachePath); ok && time.Since(updated) < ttl {
				writeJSON(w, http.StatusOK, withCacheMeta(cached.payload(), updated, true, false))
				return
			}
		}
	}
	version := s.listVersion()
	out, next, err := s.fetchMessages(r.Context(), acct, folder, search, top, unread, cursor)
	if err != nil {
		if cachePath != "" {
			if cached, updated, ok := cacheRead[messagePage](cachePath); ok && len(cached.Messages) > 0 {
				payload := withCacheMeta(cached.payload(), updated, true, true)
				payload["error"] = err.Error() // a missing connection, or an expired sign-in
				writeJSON(w, http.StatusOK, payload)
				return
			}
		}
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	page := messagePage{Messages: out, Next: next}
	if cachePath != "" {
		storeList(s, cachePath, version, page)
	}
	writeJSON(w, http.StatusOK, withCacheMeta(page.payload(), time.Now(), false, false))
}

func (s *Server) fetchMessages(
	ctx context.Context, acct *config.Account, folder, search string, top int, unread bool, cursor string,
) ([]messageSummary, string, error) {
	out := []messageSummary{}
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
	msgs, more, err := c.ListPage(imapFolder(folder), imapmail.PageOptions{Offset: offset, Limit: top, Unread: unread, Query: search})
	if err != nil {
		return nil, "", err
	}
	next := ""
	if more {
		next = "off:" + strconv.Itoa(offset+top)
	}
	for _, m := range msgs {
		out = append(out, imapSummary(m))
	}
	return out, next, nil
}

// shortNames joins the first names and counts the others.
func shortNames(names []string) string {
	const shown = 3
	if more := len(names) - shown; more > 0 {
		return strings.Join(names[:shown], ", ") + " +" + strconv.Itoa(more)
	}
	return strings.Join(names, ", ")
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
	names := make([]string, 0, len(m.ToRecipients))
	for _, r := range m.ToRecipients {
		names = append(names, cmp.Or(r.EmailAddress.Name, r.EmailAddress.Address))
	}
	sum.To = shortNames(names)
	return sum
}

func imapSummary(m imapmail.MessageSummary) messageSummary {
	read := false
	for _, f := range m.Flags {
		if f == "\\Seen" {
			read = true
		}
	}
	return messageSummary{
		ID:       strconv.FormatUint(uint64(m.UID), 10),
		Subject:  m.Subject,
		From:     m.FromAddress,
		FromName: m.FromName,
		To:       shortNames(m.To),
		Date:     m.Date.Format("2006-01-02T15:04:05Z07:00"),
		Read:     read,
	}
}
