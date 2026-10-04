package server

import (
	"context"
	"fmt"
	"net/http"
	"outlookgo/internal/graph"
	"outlookgo/internal/imapmail"
	"strconv"
	"strings"
)

type actionRequest struct {
	Account string   `json:"account"`
	Folder  string   `json:"folder"`
	IDs     []string `json:"ids"`
	Action  string   `json:"action"` // read | unread | move | delete | archive | junk
	Dest    string   `json:"dest"`
}

func (s *Server) handleAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, fmt.Errorf("POST required"))
		return
	}
	var req actionRequest
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	acct, err := s.account(req.Account)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if len(req.IDs) == 0 {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("ids is required"))
		return
	}
	ctx := r.Context()

	if isGraph(acct) {
		client := graph.NewClient(*acct)
		for _, id := range req.IDs {
			if err := graphAction(ctx, client, id, req.Action, req.Dest); err != nil {
				writeErr(w, http.StatusBadGateway, err)
				return
			}
		}
		s.invalidateMailCaches(acct.Key(), req.IDs)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}

	c, err := s.connectIMAP(acct)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	defer c.Close()
	uids := make([]uint32, 0, len(req.IDs))
	for _, id := range req.IDs {
		uid, err := strconv.ParseUint(id, 10, 32)
		if err != nil {
			writeErr(w, http.StatusBadRequest, fmt.Errorf("IMAP message id must be a numeric UID, got %q", id))
			return
		}
		uids = append(uids, uint32(uid))
	}
	mbox := imapFolder(req.Folder)
	switch req.Action {
	case "read", "unread":
		err = c.MarkSeen(mbox, uids, req.Action == "read")
	case "move":
		if req.Dest == "" {
			err = fmt.Errorf("dest is required for move")
		} else {
			err = c.Move(mbox, uids, req.Dest)
		}
	case "delete":
		err = c.Delete(mbox, uids, false)
	case "archive":
		if dest, ferr := findSpecial(c, "archive"); ferr != nil {
			err = ferr
		} else {
			err = c.Move(mbox, uids, dest)
		}
	case "junk":
		if dest, ferr := findSpecial(c, "junk"); ferr != nil {
			err = ferr
		} else {
			err = c.Move(mbox, uids, dest)
		}
	default:
		err = fmt.Errorf("unknown action %q", req.Action)
	}
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	s.invalidateMailCaches(acct.Key(), req.IDs)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// invalidateMailCaches drops list caches (flags/moves changed them) and the
// bodies of the messages that were acted on.
func (s *Server) invalidateMailCaches(accountKey string, ids []string) {
	s.invalidateMessageLists(accountKey)
	s.invalidateMessages(accountKey, ids...)
}

func graphAction(ctx context.Context, client *graph.Client, id, action, dest string) error {
	switch action {
	case "read":
		return client.SetRead(ctx, id, true)
	case "unread":
		return client.SetRead(ctx, id, false)
	case "move":
		if dest == "" {
			return fmt.Errorf("dest is required for move")
		}
		_, err := client.MoveMessage(ctx, id, dest)
		return err
	case "delete":
		if dest == "permanent" {
			return client.DeleteMessage(ctx, id)
		}
		_, err := client.MoveMessage(ctx, id, graph.FolderDeletedItems)
		return err
	case "archive":
		_, err := client.MoveMessage(ctx, id, graph.FolderArchive)
		return err
	case "junk":
		_, err := client.MoveMessage(ctx, id, graph.FolderJunkEmail)
		return err
	default:
		return fmt.Errorf("unknown action %q", action)
	}
}

// findSpecial resolves archive/junk mailboxes for IMAP accounts.
func findSpecial(c *imapmail.Client, kind string) (string, error) {
	folders, err := c.Folders()
	if err != nil {
		return "", err
	}
	match := func(attrs []string, names []string) bool {
		for _, a := range attrs {
			for _, want := range names {
				if strings.EqualFold(a, want) {
					return true
				}
			}
		}
		return false
	}
	for _, f := range folders {
		attrs := make([]string, 0, len(f.Attrs))
		for _, a := range f.Attrs {
			attrs = append(attrs, string(a))
		}
		switch kind {
		case "archive":
			if match(attrs, []string{`\Archive`, `\All`}) || strings.EqualFold(f.Name, "Archive") || strings.EqualFold(f.Name, "All Mail") {
				return f.Name, nil
			}
		case "junk":
			if match(attrs, []string{`\Junk`}) || strings.EqualFold(f.Name, "Junk") || strings.EqualFold(f.Name, "Junk Email") || strings.EqualFold(f.Name, "Spam") {
				return f.Name, nil
			}
		}
	}
	return "", fmt.Errorf("no %s folder found for this account", kind)
}
