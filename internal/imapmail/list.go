package imapmail

import (
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
)

// MessageSummary is a listed message header.
type MessageSummary struct {
	UID     uint32
	Subject string
	From    string
	Date    time.Time
	Flags   []string
	Size    int64
}

// List returns the most recent messages of a folder.
func (c *Client) List(folder string, limit int) ([]MessageSummary, error) {
	if folder == "" {
		folder = "INBOX"
	}
	sel, err := c.c.Select(folder, nil).Wait()
	if err != nil {
		return nil, err
	}
	if sel.NumMessages == 0 {
		return nil, nil
	}
	if limit <= 0 {
		limit = 25
	}
	n := uint32(limit)
	if n > sel.NumMessages {
		n = sel.NumMessages
	}
	start := sel.NumMessages - n + 1
	seqset := imap.SeqSet{{Start: start, Stop: sel.NumMessages}}

	opts := &imap.FetchOptions{
		Envelope:     true,
		Flags:        true,
		UID:          true,
		InternalDate: true,
		RFC822Size:   true,
	}
	msgs, err := c.c.Fetch(seqset, opts).Collect()
	if err != nil {
		return nil, err
	}
	out := make([]MessageSummary, 0, len(msgs))
	for _, m := range msgs {
		s := MessageSummary{UID: uint32(m.UID), Size: m.RFC822Size, Date: m.InternalDate}
		if m.Envelope != nil {
			s.Subject = m.Envelope.Subject
			s.From = formatAddresses(m.Envelope.From)
		}
		for _, f := range m.Flags {
			s.Flags = append(s.Flags, string(f))
		}
		out = append(out, s)
	}
	// Newest first.
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

// Search performs a server-side text search and returns matching UIDs.
func (c *Client) Search(folder, query string, limit int) ([]MessageSummary, error) {
	if folder == "" {
		folder = "INBOX"
	}
	if _, err := c.c.Select(folder, nil).Wait(); err != nil {
		return nil, err
	}
	data, err := c.c.UIDSearch(&imap.SearchCriteria{Text: []string{query}}, nil).Wait()
	if err != nil {
		return nil, err
	}
	uids := data.AllUIDs()
	if len(uids) == 0 {
		return nil, nil
	}
	if limit <= 0 {
		limit = 25
	}
	if len(uids) > limit {
		uids = uids[len(uids)-limit:]
	}
	set := imap.UIDSetNum(uids...)
	opts := &imap.FetchOptions{Envelope: true, Flags: true, UID: true, InternalDate: true, RFC822Size: true}
	msgs, err := c.c.Fetch(set, opts).Collect()
	if err != nil {
		return nil, err
	}
	out := make([]MessageSummary, 0, len(msgs))
	for _, m := range msgs {
		s := MessageSummary{UID: uint32(m.UID), Size: m.RFC822Size, Date: m.InternalDate}
		if m.Envelope != nil {
			s.Subject = m.Envelope.Subject
			s.From = formatAddresses(m.Envelope.From)
		}
		for _, f := range m.Flags {
			s.Flags = append(s.Flags, string(f))
		}
		out = append(out, s)
	}
	return out, nil
}

// MarkSeen sets or clears the \Seen flag.
func (c *Client) MarkSeen(folder string, uids []uint32, seen bool) error {
	if folder == "" {
		folder = "INBOX"
	}
	if _, err := c.c.Select(folder, nil).Wait(); err != nil {
		return err
	}
	op := imap.StoreFlagsAdd
	if !seen {
		op = imap.StoreFlagsDel
	}
	set := uidSet(uids)
	cmd := c.c.Store(set, &imap.StoreFlags{Op: op, Silent: true, Flags: []imap.Flag{imap.FlagSeen}}, nil)
	_, err := cmd.Collect()
	return err
}

func uidSet(uids []uint32) imap.UIDSet {
	var set imap.UIDSet
	for _, u := range uids {
		set = append(set, imap.UIDRange{Start: imap.UID(u), Stop: imap.UID(u)})
	}
	return set
}

// Move moves messages to another mailbox (MOVE or COPY + delete fallback).
func (c *Client) Move(folder string, uids []uint32, dest string) error {
	if folder == "" {
		folder = "INBOX"
	}
	if _, err := c.c.Select(folder, nil).Wait(); err != nil {
		return err
	}
	set := uidSet(uids)
	if _, ok := c.caps[imap.CapMove]; ok {
		_, err := c.c.Move(set, dest).Wait()
		return err
	}
	if _, err := c.c.Copy(set, dest).Wait(); err != nil {
		return err
	}
	if _, err := c.c.Store(set, &imap.StoreFlags{Op: imap.StoreFlagsAdd, Silent: true, Flags: []imap.Flag{imap.FlagDeleted}}, nil).Collect(); err != nil {
		return err
	}
	_, err := c.c.UIDExpunge(set).Collect()
	return err
}

// Delete removes messages: move to Trash, or expunge when permanent or no Trash exists.
func (c *Client) Delete(folder string, uids []uint32, permanent bool) error {
	if folder == "" {
		folder = "INBOX"
	}
	if !permanent {
		trash := c.findFolder(imap.MailboxAttrTrash, "Trash", "Deleted Items", "Deleted Messages", "Papierkorb", "Corbeille")
		if trash != "" && !strings.EqualFold(trash, folder) {
			return c.Move(folder, uids, trash)
		}
	}
	if _, err := c.c.Select(folder, nil).Wait(); err != nil {
		return err
	}
	set := uidSet(uids)
	if _, err := c.c.Store(set, &imap.StoreFlags{Op: imap.StoreFlagsAdd, Silent: true, Flags: []imap.Flag{imap.FlagDeleted}}, nil).Collect(); err != nil {
		return err
	}
	_, err := c.c.UIDExpunge(set).Collect()
	return err
}
