package server

import (
	"fmt"
	"net/http"
	"outlookgo/internal/graph"
	"strconv"
)

func (s *Server) handleAttachments(w http.ResponseWriter, r *http.Request) {
	acct, err := s.accountFromQuery(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	q := r.URL.Query()
	id := q.Get("id")
	if id == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("id is required"))
		return
	}
	ctx := r.Context()

	var out []attachmentInfo
	if isGraph(acct) {
		atts, err := graph.NewClient(*acct).ListAttachments(ctx, id)
		if err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		for _, a := range atts {
			out = append(out, attachmentInfo{ID: a.ID, Name: a.Name, ContentType: a.ContentType, Size: a.Size})
		}
	} else {
		uid, err := strconv.ParseUint(id, 10, 32)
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
		msg, err := c.Read(imapFolder(q.Get("folder")), uint32(uid))
		if err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		for i, a := range msg.Attachments {
			out = append(out, attachmentInfo{ID: strconv.Itoa(i), Name: a.Filename, ContentType: a.ContentType, Size: int64(len(a.Data))})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"attachments": out})
}

func (s *Server) handleAttachmentDownload(w http.ResponseWriter, r *http.Request) {
	acct, err := s.accountFromQuery(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	q := r.URL.Query()
	id, attID := q.Get("id"), q.Get("attId")
	if id == "" || attID == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("id and attId are required"))
		return
	}
	name := q.Get("name")
	if name == "" {
		name = "attachment"
	}
	ctx := r.Context()

	if isGraph(acct) {
		ct := "application/octet-stream"
		if atts, err := graph.NewClient(*acct).ListAttachments(ctx, id); err == nil {
			for _, a := range atts {
				if a.ID == attID && a.ContentType != "" {
					ct = a.ContentType
				}
			}
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
		if err := graph.NewClient(*acct).DownloadAttachment(ctx, id, attID, w); err != nil {
			// Headers may already be sent; log via trailer-less best effort.
			return
		}
		return
	}

	uid, err := strconv.ParseUint(id, 10, 32)
	if err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("IMAP message id must be a numeric UID"))
		return
	}
	index, err := strconv.Atoi(attID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("attachment id must be an index"))
		return
	}
	c, err := s.connectIMAP(acct)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	defer c.Close()
	msg, err := c.Read(imapFolder(q.Get("folder")), uint32(uid))
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	if index < 0 || index >= len(msg.Attachments) {
		writeErr(w, http.StatusNotFound, fmt.Errorf("attachment %d not found", index))
		return
	}
	att := msg.Attachments[index]
	ct := att.ContentType
	if ct == "" {
		ct = "application/octet-stream"
	}
	if att.Filename != "" {
		name = att.Filename
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	_, _ = w.Write(att.Data)
}
