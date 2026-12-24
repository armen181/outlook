package server

import (
	"context"
	"fmt"
	"net/http"
	"outlookgo/internal/config"
	"outlookgo/internal/graph"
	"outlookgo/internal/imapmail"
	"strconv"
	"sync"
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
		err := graphActions(ctx, client, req)
		// Part of the messages may have been changed before an error.
		s.afterAction(acct, req.Folder, req.IDs, req.Action)
		if err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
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
		err = c.Delete(mbox, uids, req.Dest == "permanent")
	case "archive":
		if dest, ferr := c.SpecialFolder(imapmail.KindArchive); ferr != nil {
			err = ferr
		} else {
			err = c.Move(mbox, uids, dest)
		}
	case "junk":
		if dest, ferr := c.SpecialFolder(imapmail.KindJunk); ferr != nil {
			err = ferr
		} else {
			err = c.Move(mbox, uids, dest)
		}
	default:
		err = fmt.Errorf("unknown action %q", req.Action)
	}
	s.afterAction(acct, req.Folder, req.IDs, req.Action)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// afterAction brings the caches in line with changed messages. Marking one as
// read keeps its offline copy; moved or deleted messages are forgotten.
func (s *Server) afterAction(acct *config.Account, folder string, ids []string, action string) {
	s.invalidateMessageLists(acct.Key())
	for _, id := range ids {
		key := bodyKey(acct, folder, id)
		if action != "read" && action != "unread" {
			s.invalidateMessages(acct.Key(), key)
			continue
		}
		path := s.mailCachePath(bodyCacheName(acct.Key(), key))
		if detail, _, ok := cacheRead[messageDetail](path); ok {
			detail.Read = action == "read"
			_ = cacheWrite(path, detail)
		}
	}
}

// graphActions applies the action to all messages, a few at a time, and
// returns the first error.
func graphActions(ctx context.Context, client *graph.Client, req actionRequest) error {
	const parallel = 4 // the limit of concurrent requests per mailbox
	var (
		wg    sync.WaitGroup
		once  sync.Once
		first error
		slots = make(chan struct{}, parallel)
	)
	for _, id := range req.IDs {
		slots <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-slots; wg.Done() }()
			if err := graphAction(ctx, client, id, req.Action, req.Dest); err != nil {
				once.Do(func() { first = err })
			}
		}()
	}
	wg.Wait()
	return first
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
