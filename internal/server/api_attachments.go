package server

import (
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"outlookgo/internal/config"
	"outlookgo/internal/graph"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

func (s *Server) handleAttachments(w http.ResponseWriter, r *http.Request) {
	acct, err := s.accountFromQuery(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	q := r.URL.Query()
	if q.Get("id") == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("id is required"))
		return
	}
	var out []attachmentInfo
	if isGraph(acct) {
		var atts []graph.Attachment
		atts, err = graph.NewClient(*acct).ListAttachments(r.Context(), q.Get("id"))
		out = attachmentInfos(atts, nil)
	} else {
		var detail *messageDetail
		if detail, err = s.imapDetail(acct, q.Get("folder"), q.Get("id"), false); err == nil {
			out = detail.Attachments
		}
	}
	if err != nil {
		writeErr(w, errStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"attachments": out})
}

// attachmentRef identifies one attachment of a message.
type attachmentRef struct {
	Account string `json:"account"`
	Folder  string `json:"folder"`
	ID      string `json:"id"`
	AttID   string `json:"attId"`
	Name    string `json:"name"`
}

// copyAttachment writes the attachment's bytes to w. Nothing has been written
// when the server refuses it.
func (s *Server) copyAttachment(r *http.Request, acct *config.Account, ref attachmentRef, w io.Writer) error {
	if ref.ID == "" || ref.AttID == "" {
		return badRequest("id and attId are required")
	}
	if isGraph(acct) {
		return graph.NewClient(*acct).DownloadAttachment(r.Context(), ref.ID, ref.AttID, w)
	}
	uid, err := strconv.ParseUint(ref.ID, 10, 32)
	if err != nil {
		return badRequest("IMAP message id must be a numeric UID")
	}
	index, err := strconv.Atoi(ref.AttID)
	if err != nil {
		return badRequest("attachment id must be an index")
	}
	msg, err := s.readIMAP(acct, ref.Folder, uint32(uid))
	if err != nil {
		return err
	}
	if index < 0 || index >= len(msg.Attachments) {
		return &statusError{http.StatusNotFound, fmt.Sprintf("attachment %d not found", index)}
	}
	_, err = w.Write(msg.Attachments[index].Data)
	return err
}

// firstWrite runs before the first byte, so an error can still be answered
// with a proper status.
type firstWrite struct {
	io.Writer
	before func()
}

func (f *firstWrite) Write(b []byte) (int, error) {
	if f.before != nil {
		f.before()
		f.before = nil
	}
	return f.Writer.Write(b)
}

func (s *Server) handleAttachmentDownload(w http.ResponseWriter, r *http.Request) {
	acct, err := s.accountFromQuery(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	q := r.URL.Query()
	ref := attachmentRef{Folder: q.Get("folder"), ID: q.Get("id"), AttID: q.Get("attId"), Name: q.Get("name")}
	name := safeFileName(ref.Name)
	out := &firstWrite{Writer: w, before: func() {
		ct := mime.TypeByExtension(filepath.Ext(name))
		if ct == "" {
			ct = "application/octet-stream"
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	}}
	err = s.copyAttachment(r, acct, ref, out)
	switch {
	case err == nil && out.before != nil: // an empty file
		out.before()
	case err != nil && out.before != nil:
		writeErr(w, errStatus(err), err)
	case err != nil:
		log.Printf("attachment download interrupted: %v", err)
		panic(http.ErrAbortHandler) // the browser must not take it as complete
	}
}

// SetDownloadsDir lets the desktop window save attachments itself; it has no
// browser download manager.
func (s *Server) SetDownloadsDir(dir string) { s.downloadsDir = dir }

// handleAttachmentSave stores an attachment in the downloads folder.
func (s *Server) handleAttachmentSave(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, fmt.Errorf("POST required"))
		return
	}
	if s.downloadsDir == "" {
		writeErr(w, http.StatusNotFound, fmt.Errorf("saving to disk is only available in the desktop app"))
		return
	}
	var ref attachmentRef
	if err := readJSON(r, &ref); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	acct, err := s.account(ref.Account)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	f, err := createUnique(s.downloadsDir, safeFileName(ref.Name))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, fmt.Errorf("save attachment: %w", err))
		return
	}
	err = s.copyAttachment(r, acct, ref, f)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(f.Name())
		writeErr(w, errStatus(err), fmt.Errorf("save attachment: %w", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": filepath.Base(f.Name()), "dir": s.downloadsDir})
}

// handleDownloadsOpen shows the downloads folder in the file manager.
func (s *Server) handleDownloadsOpen(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || s.downloadsDir == "" {
		writeErr(w, http.StatusNotFound, fmt.Errorf("not available"))
		return
	}
	if err := openBrowser(s.downloadsDir); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// createUnique creates name in dir, numbering it when it is taken.
func createUnique(dir, name string) (*os.File, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 0; ; i++ {
		candidate := name
		if i > 0 {
			candidate = fmt.Sprintf("%s (%d)%s", base, i, ext)
		}
		f, err := os.OpenFile(filepath.Join(dir, candidate), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil || !os.IsExist(err) || i == 999 {
			return f, err
		}
	}
}

const maxFileName = 200 // bytes; common file systems allow 255

// safeFileName turns a sender-chosen name into a plain, visible file name.
func safeFileName(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name)
	name = name[strings.LastIndexAny(name, `/\`)+1:]
	name = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(name), "."))
	if ext := filepath.Ext(name); len(name) > maxFileName && len(ext) < 20 {
		name = strings.ToValidUTF8(name[:maxFileName-len(ext)], "") + ext
	} else if len(name) > maxFileName {
		name = strings.ToValidUTF8(name[:maxFileName], "")
	}
	if name == "" {
		return "attachment"
	}
	return name
}
