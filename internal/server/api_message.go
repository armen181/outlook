package server

import (
	"context"
	"fmt"
	"net/http"
	"outlookgo/internal/config"
	"outlookgo/internal/graph"
	"outlookgo/internal/mailhtml"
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

	// Opened messages are cached for offline reading; they never change once
	// delivered (read/flag state lives in the list cache).
	bodyTTL := s.bodyTTL()
	if bodyTTL > 0 {
		cachePath := s.mailCachePath(bodyCacheName(acct.Key(), bodyKey(acct, folder, id)))
		if !forceRefresh(r) {
			if cached, updated, ok := cacheRead[messageDetail](cachePath); ok && time.Since(updated) < bodyTTL {
				cached.Cached = true
				writeJSON(w, http.StatusOK, cached)
				return
			}
		}
	}

	detail, err := s.messageDetail(r.Context(), acct, folder, id, true)
	if err != nil {
		writeErr(w, errStatus(err), err)
		return
	}
	if bodyTTL > 0 && detail.AttachmentsError == "" {
		_ = cacheWrite(s.mailCachePath(bodyCacheName(acct.Key(), bodyKey(acct, folder, id))), *detail)
	}
	writeJSON(w, http.StatusOK, *detail)
}

// bodyKey identifies a message in the cache. IMAP numbers messages per folder.
func bodyKey(acct *config.Account, folder, id string) string {
	if isGraph(acct) {
		return id
	}
	return imapFolder(folder) + "\x00" + id
}

// messageDetail fetches a message with its attachment list, for the page with
// its pictures and for AI agents without: they would only get base64 text.
func (s *Server) messageDetail(ctx context.Context, acct *config.Account, folder, id string, pictures bool) (*messageDetail, error) {
	if isGraph(acct) {
		return graphDetail(ctx, graph.NewClient(*acct), id, pictures)
	}
	return s.imapDetail(acct, folder, id, pictures)
}

func graphDetail(ctx context.Context, client *graph.Client, id string, pictures bool) (*messageDetail, error) {
	m, err := client.GetMessage(ctx, id)
	if err != nil {
		return nil, err
	}
	detail := detailFromGraph(m)
	// Microsoft does not count pictures inside the text as attachments.
	if (m.HasAttachments != nil && *m.HasAttachments) || len(mailhtml.PictureIDs(detail.HTML)) > 0 {
		// The text is still worth showing when only this request fails.
		atts, err := client.ListAttachments(ctx, id)
		if err != nil {
			detail.AttachmentsError = err.Error()
			return &detail, nil
		}
		var shown map[string]bool
		if pictures {
			detail.HTML, shown = embedPictures(ctx, client, id, detail.HTML, atts)
		}
		detail.Attachments = attachmentInfos(atts, shown)
	}
	return &detail, nil
}

// attachmentInfos lists the attachments; shown are those visible in the text.
func attachmentInfos(atts []graph.Attachment, shown map[string]bool) []attachmentInfo {
	out := make([]attachmentInfo, 0, len(atts))
	for _, a := range atts {
		out = append(out, attachmentInfo{ID: a.ID, Name: a.Name, ContentType: a.ContentType, Size: a.Size, Inline: shown[a.ID]})
	}
	return out
}

func (s *Server) imapDetail(acct *config.Account, folder, id string, pictures bool) (*messageDetail, error) {
	uid, err := strconv.ParseUint(id, 10, 32)
	if err != nil {
		return nil, badRequest(fmt.Sprintf("IMAP message id must be a numeric UID, got %q", id))
	}
	msg, err := s.readIMAP(acct, folder, uint32(uid))
	if err != nil {
		return nil, err
	}
	detail := &messageDetail{
		ID:      id,
		Subject: msg.Subject,
		From:    msg.From,
		To:      msg.To,
		Cc:      msg.Cc,
		ReplyTo: msg.ReplyTo,
		Date:    msg.Date.Format("2006-01-02T15:04:05Z07:00"),
		Read:    msg.Read,
		Text:    msg.PlainText(),
		HTML:    msg.HTML,
	}
	var shown map[int]bool
	if pictures {
		detail.HTML, shown = msg.HTMLWithImages()
	}
	for i, a := range msg.Attachments {
		detail.Attachments = append(detail.Attachments, attachmentInfo{
			ID: strconv.Itoa(i), Name: a.Filename, ContentType: a.ContentType, Size: int64(len(a.Data)), Inline: shown[i],
		})
	}
	return detail, nil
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
	d.ReplyTo = formatRecipients(m.ReplyTo)
	if m.IsRead != nil {
		d.Read = *m.IsRead
	}
	if m.Body != nil {
		// Graph says "html", the legacy Outlook REST API says "HTML".
		if m.Body.IsHTML() {
			d.HTML = m.Body.Content
			d.Text = mailhtml.Text(m.Body.Content)
		} else {
			d.Text = m.Body.Content
		}
	}
	return d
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
