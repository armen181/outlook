package server

import (
	"context"
	"fmt"
	"net/http"
	"outlookgo/internal/config"
	"outlookgo/internal/graph"
	"strconv"
	"strings"
	"time"
)

func (s *Server) handleMessage(w http.ResponseWriter, r *http.Request) {
	acct, err := s.accountFromQuery(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	q := r.URL.Query()
	id := q.Get("id")
	folder := q.Get("folder")
	if id == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("id is required"))
		return
	}
	ctx := r.Context()

	// Opened messages are cached for offline reading; they never change once
	// delivered (read/flag state lives in the list cache).
	bodyTTL := s.bodyTTL()
	cachePath := ""
	if bodyTTL > 0 {
		cachePath = s.mailCachePath(bodyCacheName(acct.Key(), id))
		if !forceRefresh(r) {
			if cached, updated, ok := cacheRead[messageDetail](cachePath); ok && time.Since(updated) < bodyTTL {
				cached.Cached = true
				writeJSON(w, http.StatusOK, cached)
				return
			}
		}
	}

	if isGraph(acct) {
		detail, err := s.messageDetail(ctx, acct, id)
		if err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		writeJSON(w, http.StatusOK, *detail)
		return
	}

	uid, err := strconv.ParseUint(id, 10, 32)
	if err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("IMAP message id must be a numeric UID, got %q", id))
		return
	}
	c, err := s.connectIMAP(acct)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	defer c.Close()
	msg, err := c.Read(imapFolder(folder), uint32(uid))
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	detail := messageDetail{
		ID:      id,
		Subject: msg.Subject,
		From:    msg.From,
		To:      msg.To,
		Cc:      msg.Cc,
		Date:    msg.Date.Format("2006-01-02T15:04:05Z07:00"),
		Text:    msg.Text,
		HTML:    msg.HTML,
	}
	for i, a := range msg.Attachments {
		detail.Attachments = append(detail.Attachments, attachmentInfo{
			ID: strconv.Itoa(i), Name: a.Filename, ContentType: a.ContentType, Size: int64(len(a.Data)),
		})
	}
	if cachePath != "" {
		_ = cacheWrite(cachePath, detail)
	}
	writeJSON(w, http.StatusOK, detail)
}

// messageDetail fetches a message (with attachments) for Graph accounts,
// caching the body for offline reading. Shared by the HTTP API and MCP tools.
func (s *Server) messageDetail(ctx context.Context, acct *config.Account, id string) (*messageDetail, error) {
	client := graph.NewClient(*acct)
	m, err := client.GetMessage(ctx, id)
	if err != nil {
		return nil, err
	}
	detail := detailFromGraph(m)
	if m.HasAttachments != nil && *m.HasAttachments {
		if atts, err := client.ListAttachments(ctx, id); err == nil {
			for _, a := range atts {
				detail.Attachments = append(detail.Attachments, attachmentInfo{ID: a.ID, Name: a.Name, ContentType: a.ContentType, Size: a.Size})
			}
		}
	}
	if ttl := s.bodyTTL(); ttl > 0 {
		_ = cacheWrite(s.mailCachePath(bodyCacheName(acct.Key(), id)), detail)
	}
	return &detail, nil
}

func detailFromGraph(m *graph.Message) messageDetail {
	d := messageDetail{
		ID:      m.ID,
		Subject: m.Subject,
		Date:    m.ReceivedDateTime,
		WebLink: m.WebLink,
	}
	if m.From != nil {
		d.From = formatAddr(m.From)
	}
	d.To = formatRecipients(m.ToRecipients)
	d.Cc = formatRecipients(m.CcRecipients)
	if m.IsRead != nil {
		d.Read = *m.IsRead
	}
	if m.Body != nil {
		// Graph says "html", the legacy Outlook REST API says "HTML".
		if m.Body.IsHTML() {
			d.HTML = m.Body.Content
			d.Text = htmlToText(m.Body.Content)
		} else {
			d.Text = m.Body.Content
		}
	}
	return d
}

// htmlToText strips markup for previews and plain-text fallbacks.
func htmlToText(in string) string {
	var b strings.Builder
	inTag := false
	for _, r := range in {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
		case !inTag:
			b.WriteRune(r)
		}
	}
	// Collapse whitespace so previews stay on one line.
	return strings.Join(strings.Fields(b.String()), " ")
}

func formatAddr(r *graph.Recipient) string {
	if r == nil {
		return ""
	}
	if r.EmailAddress.Name != "" {
		return fmt.Sprintf("%s <%s>", r.EmailAddress.Name, r.EmailAddress.Address)
	}
	return r.EmailAddress.Address
}

func formatRecipients(list []graph.Recipient) string {
	parts := make([]string, 0, len(list))
	for i := range list {
		parts = append(parts, formatAddr(&list[i]))
	}
	return strings.Join(parts, ", ")
}
