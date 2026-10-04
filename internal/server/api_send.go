package server

import (
	"encoding/base64"
	"fmt"
	"net/http"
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

type sendRequest struct {
	Account     string           `json:"account"`
	To          []string         `json:"to"`
	Cc          []string         `json:"cc"`
	Bcc         []string         `json:"bcc"`
	Subject     string           `json:"subject"`
	Body        string           `json:"body"`
	HTML        bool             `json:"html"`
	Attachments []sendAttachment `json:"attachments,omitempty"`
}

// attachmentsFor converts uploaded attachments for the Graph client.
func attachmentsFor(list []sendAttachment) ([]graph.Attachment, error) {
	out := make([]graph.Attachment, 0, len(list))
	for _, a := range list {
		data, err := base64.StdEncoding.DecodeString(a.DataBase64)
		if err != nil {
			return nil, fmt.Errorf("attachment %q: invalid base64 data", a.Name)
		}
		if int64(len(data)) > maxAttachmentBytes {
			return nil, fmt.Errorf("attachment %q is larger than 25 MB", a.Name)
		}
		ct := a.ContentType
		if ct == "" {
			ct = "application/octet-stream"
		}
		if a.Inline {
			out = append(out, graph.InlineAttachment(a.Name, ct, data, a.ContentID))
			continue
		}
		out = append(out, graph.FileAttachment(a.Name, ct, data))
	}
	return out, nil
}

// maxAttachmentBytes mirrors Microsoft's per-message attachment limit.
const maxAttachmentBytes = 25 << 20

func (s *Server) handleSend(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, fmt.Errorf("POST required"))
		return
	}
	var req sendRequest
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if len(req.To) == 0 {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("at least one recipient is required"))
		return
	}
	acct, err := s.account(req.Account)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	ctx := r.Context()

	if isGraph(acct) {
		ct := "text"
		if req.HTML {
			ct = "html"
		}
		msg := graph.DraftMessage{
			Subject: req.Subject,
			Body:    &graph.ItemBody{ContentType: ct, Content: req.Body},
		}
		msg.ToRecipients = toRecipients(req.To)
		msg.CcRecipients = toRecipients(req.Cc)
		msg.BccRecipients = toRecipients(req.Bcc)
		if len(req.Attachments) > 0 {
			atts, err := attachmentsFor(req.Attachments)
			if err != nil {
				writeErr(w, http.StatusBadRequest, err)
				return
			}
			msg.Attachments = atts
		}
		if err := graph.NewClient(*acct).SendMessage(ctx, msg, true); err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		s.invalidateMessageLists(acct.Key())
	} else {
		secret, err := imapmail.SecretFor(*acct)
		if err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		out := imapmail.Outgoing{From: acct.Email, To: req.To, Cc: req.Cc, Bcc: req.Bcc, Subject: req.Subject}
		if req.HTML {
			out.HTMLBody = req.Body
		} else {
			out.TextBody = req.Body
		}
		if err := imapmail.Send(*acct, secret, out); err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func toRecipients(addrs []string) []graph.Recipient {
	out := make([]graph.Recipient, 0, len(addrs))
	for _, a := range addrs {
		if strings.TrimSpace(a) != "" {
			out = append(out, graph.Recipient{EmailAddress: graph.EmailAddress{Address: strings.TrimSpace(a)}})
		}
	}
	return out
}

type replyRequest struct {
	Account string `json:"account"`
	Folder  string `json:"folder"`
	ID      string `json:"id"`
	All     bool   `json:"all"`
	Body    string `json:"body"`
}

func (s *Server) handleReply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, fmt.Errorf("POST required"))
		return
	}
	var req replyRequest
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	acct, err := s.account(req.Account)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	ctx := r.Context()

	if isGraph(acct) {
		if err := graph.NewClient(*acct).Reply(ctx, req.ID, req.Body, req.All); err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		s.invalidateMessageLists(acct.Key())
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}

	uid, err := strconv.ParseUint(req.ID, 10, 32)
	if err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("IMAP message id must be a numeric UID"))
		return
	}
	c, err := s.connectIMAP(acct)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	defer c.Close()
	out, err := c.BuildReply(imapFolder(req.Folder), uint32(uid), acct.Email, req.All, req.Body)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	secret, err := imapmail.SecretFor(*acct)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	if err := imapmail.Send(*acct, secret, *out); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

type forwardRequest struct {
	Account string   `json:"account"`
	Folder  string   `json:"folder"`
	ID      string   `json:"id"`
	To      []string `json:"to"`
	Body    string   `json:"body"`
}

func (s *Server) handleForward(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, fmt.Errorf("POST required"))
		return
	}
	var req forwardRequest
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	acct, err := s.account(req.Account)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if len(req.To) == 0 {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("at least one recipient is required"))
		return
	}
	ctx := r.Context()

	if isGraph(acct) {
		if err := graph.NewClient(*acct).Forward(ctx, req.ID, req.Body, req.To); err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		s.invalidateMessageLists(acct.Key())
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}

	uid, err := strconv.ParseUint(req.ID, 10, 32)
	if err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("IMAP message id must be a numeric UID"))
		return
	}
	c, err := s.connectIMAP(acct)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	defer c.Close()
	out, err := c.BuildForward(imapFolder(req.Folder), uint32(uid), acct.Email, req.To, req.Body)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	secret, err := imapmail.SecretFor(*acct)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	if err := imapmail.Send(*acct, secret, *out); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
