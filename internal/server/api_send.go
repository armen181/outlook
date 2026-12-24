package server

import (
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"outlookgo/internal/config"
	"outlookgo/internal/graph"
	"outlookgo/internal/imapmail"
	"strconv"
	"strings"
)

// sendAttachment is an attachment uploaded with a message.
type sendAttachment struct {
	Name        string `json:"name"`
	ContentType string `json:"contentType"`
	DataBase64  string `json:"dataBase64"`
	Inline      bool   `json:"inline,omitempty"`
	ContentID   string `json:"contentId,omitempty"`
}

// composed is what the user entered in the compose window.
type composed struct {
	To          []string         `json:"to"`
	Cc          []string         `json:"cc"`
	Bcc         []string         `json:"bcc"`
	Subject     string           `json:"subject"`
	Body        string           `json:"body"`
	HTML        bool             `json:"html"`
	Attachments []sendAttachment `json:"attachments,omitempty"`
}

type sendRequest struct {
	Account string `json:"account"`
	composed
}

const (
	// maxAttachmentBytes mirrors Microsoft's per-message attachment limit.
	maxAttachmentBytes = 25 << 20
	// maxSendBytes is that limit in base64 plus room for the text.
	maxSendBytes = 36 << 20
)

// hasRecipients reports whether the message goes to anyone, if only as a copy.
func (c *composed) hasRecipients() bool { return len(c.To)+len(c.Cc)+len(c.Bcc) > 0 }

// checkAttachments verifies the uploaded files without decoding them into
// memory.
func (c *composed) checkAttachments() error {
	total := int64(0)
	for i := range c.Attachments {
		a := &c.Attachments[i]
		if a.ContentType == "" {
			a.ContentType = "application/octet-stream"
		}
		n, err := io.Copy(io.Discard, base64.NewDecoder(base64.StdEncoding, strings.NewReader(a.DataBase64)))
		if err != nil {
			return fmt.Errorf("attachment %q: invalid base64 data", a.Name)
		}
		if total += n; total > maxAttachmentBytes {
			return fmt.Errorf("the attachments are larger than 25 MB in total")
		}
	}
	return nil
}

// graphDraft converts the message for the Graph client.
func (c *composed) graphDraft() (graph.DraftMessage, error) {
	msg := graph.DraftMessage{Subject: c.Subject, Body: &graph.ItemBody{ContentType: "text", Content: c.Body}}
	if c.HTML {
		msg.Body.ContentType = "html"
	}
	for _, field := range []struct {
		dst  *[]graph.Recipient
		list []string
	}{{&msg.ToRecipients, c.To}, {&msg.CcRecipients, c.Cc}, {&msg.BccRecipients, c.Bcc}} {
		recipients, err := toRecipients(field.list)
		if err != nil {
			return msg, err
		}
		*field.dst = recipients
	}
	for _, a := range c.Attachments {
		msg.Attachments = append(msg.Attachments, graph.EncodedAttachment(a.Name, a.ContentType, a.DataBase64, a.Inline, a.ContentID))
	}
	return msg, nil
}

// imapDraft converts the message for the IMAP/SMTP client.
func (c *composed) imapDraft() (imapmail.Draft, error) {
	d := imapmail.Draft{To: c.To, Cc: c.Cc, Bcc: c.Bcc, Subject: c.Subject}
	if c.HTML {
		d.HTML = c.Body
	} else {
		d.Text = c.Body
	}
	for _, a := range c.Attachments {
		data, err := base64.StdEncoding.DecodeString(a.DataBase64)
		if err != nil {
			return d, fmt.Errorf("attachment %q: invalid base64 data", a.Name)
		}
		d.Attachments = append(d.Attachments, imapmail.OutgoingAttachment{
			Filename: a.Name, ContentType: a.ContentType, Data: data, ContentID: a.ContentID,
		})
	}
	return d, nil
}

// toRecipients parses "name@example.com" and "Name <name@example.com>". A nil
// list stays nil: replies keep the suggested recipients then.
func toRecipients(addrs []string) ([]graph.Recipient, error) {
	if addrs == nil {
		return nil, nil
	}
	out := make([]graph.Recipient, 0, len(addrs))
	for _, a := range addrs {
		if a = strings.TrimSpace(a); a == "" {
			continue
		}
		parsed, err := mail.ParseAddress(a)
		if err != nil {
			return nil, fmt.Errorf("%q is not an email address", a)
		}
		out = append(out, graph.Recipient{EmailAddress: graph.EmailAddress{Name: parsed.Name, Address: parsed.Address}})
	}
	return out, nil
}

// readComposed decodes a compose request, reporting whether it can go on.
func (s *Server) readComposed(w http.ResponseWriter, r *http.Request, req any, c *composed) bool {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, fmt.Errorf("POST required"))
		return false
	}
	if err := readJSONLimit(r, req, maxSendBytes); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return false
	}
	if err := c.checkAttachments(); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return false
	}
	return true
}

func (s *Server) handleSend(w http.ResponseWriter, r *http.Request) {
	var req sendRequest
	if !s.readComposed(w, r, &req, &req.composed) {
		return
	}
	if !req.hasRecipients() {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("at least one recipient is required"))
		return
	}
	acct, err := s.account(req.Account)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if isGraph(acct) {
		msg, err := req.graphDraft()
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		err = graph.NewClient(*acct).SendMessage(r.Context(), msg, true)
		s.finishSend(w, acct, err)
		return
	}
	d, err := req.imapDraft()
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.finishSend(w, acct, deliver(acct, &imapmail.Outgoing{
		From: acct.Email, To: d.To, Cc: d.Cc, Bcc: d.Bcc, Subject: d.Subject,
		TextBody: d.Text, HTMLBody: d.HTML, Attachments: d.Attachments,
	}))
}

// finishSend answers a send, reply or forward request.
func (s *Server) finishSend(w http.ResponseWriter, acct *config.Account, err error) {
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	s.invalidateMessageLists(acct.Key())
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func deliver(acct *config.Account, msg *imapmail.Outgoing) error {
	secret, err := imapmail.SecretFor(*acct)
	if err != nil {
		return err
	}
	return imapmail.Send(*acct, secret, *msg)
}

// responseRequest is a reply or forward. Fields left out of the request keep
// what the mail server suggests; with only a plain body it is a quick reply.
type responseRequest struct {
	Account string `json:"account"`
	Folder  string `json:"folder"`
	ID      string `json:"id"`
	All     bool   `json:"all"`
	composed
}

// quick reports whether the request carries nothing but a plain-text comment.
func (r *responseRequest) quick() bool {
	return !r.HTML && r.Subject == "" && r.Cc == nil && r.Bcc == nil && len(r.Attachments) == 0
}

func (s *Server) handleReply(w http.ResponseWriter, r *http.Request) {
	s.handleResponse(w, r, graph.ResponseReply)
}

func (s *Server) handleForward(w http.ResponseWriter, r *http.Request) {
	s.handleResponse(w, r, graph.ResponseForward)
}

func (s *Server) handleResponse(w http.ResponseWriter, r *http.Request, kind string) {
	var req responseRequest
	if !s.readComposed(w, r, &req, &req.composed) {
		return
	}
	acct, err := s.account(req.Account)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	forward := kind == graph.ResponseForward
	if req.All && !forward {
		kind = graph.ResponseReplyAll
	}
	if (forward || req.To != nil) && !req.hasRecipients() {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("at least one recipient is required"))
		return
	}

	if !isGraph(acct) {
		s.respondIMAP(w, acct, &req, forward)
		return
	}
	msg, err := req.graphDraft()
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	client := graph.NewClient(*acct)
	switch {
	case forward && req.quick():
		err = client.Forward(r.Context(), req.ID, req.Body, req.To)
	case !forward && req.quick() && req.To == nil:
		err = client.Reply(r.Context(), req.ID, req.Body, req.All)
	default:
		err = client.SendResponse(r.Context(), kind, req.ID, msg)
	}
	s.finishSend(w, acct, err)
}

func (s *Server) respondIMAP(w http.ResponseWriter, acct *config.Account, req *responseRequest, forward bool) {
	uid, err := strconv.ParseUint(req.ID, 10, 32)
	if err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("IMAP message id must be a numeric UID"))
		return
	}
	d, err := req.imapDraft()
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	orig, err := s.readIMAP(acct, req.Folder, uint32(uid))
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	var out *imapmail.Outgoing
	if forward {
		out, err = orig.Forward(acct.Email, d)
	} else {
		out, err = orig.Reply(acct.Email, req.All, d)
	}
	if err == nil {
		err = deliver(acct, out)
	}
	s.finishSend(w, acct, err)
}
