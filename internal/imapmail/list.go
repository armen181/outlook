package imapmail

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
)

// MessageSummary is a listed message header.
type MessageSummary struct {
	UID         uint32
	Subject     string
	From        string // name and address of the sender
	FromName    string
	FromAddress string
	To          []string // names of the recipients, or their addresses
	Date        time.Time
	Flags       []string
	Size        int64
}

// PageOptions selects a page of messages, newest first.
type PageOptions struct {
	Offset int
	Limit  int
	Unread bool   // only messages without the \Seen flag
	Query  string // server-side text search
}

// List returns the most recent messages of a folder.
func (c *Client) List(folder string, limit int) ([]MessageSummary, error) {
	msgs, _, err := c.ListPage(folder, PageOptions{Limit: limit})
	return msgs, err
}

// Search performs a server-side text search, newest messages first.
func (c *Client) Search(folder, query string, limit int) ([]MessageSummary, error) {
	msgs, _, err := c.ListPage(folder, PageOptions{Limit: limit, Query: query})
	return msgs, err
}

// ListPage returns one page of a folder and whether older messages follow. Only
// the headers of that page are transferred.
func (c *Client) ListPage(folder string, opts PageOptions) ([]MessageSummary, bool, error) {
	if folder == "" {
		folder = "INBOX"
	}
	if opts.Limit <= 0 {
		opts.Limit = 25
	}
	sel, err := c.c.Select(folder, nil).Wait()
	if err != nil {
		return nil, false, err
	}
	if opts.Query == "" && !opts.Unread {
		first, last, more := pageRange(int(sel.NumMessages), opts)
		if last == 0 {
			return nil, false, nil
		}
		msgs, err := c.fetchSummaries(imap.SeqSet{{Start: uint32(first), Stop: uint32(last)}})
		return msgs, more, err
	}

	criteria := &imap.SearchCriteria{}
	if opts.Query != "" {
		criteria.Text = []string{opts.Query}
	}
	if opts.Unread {
		criteria.NotFlag = []imap.Flag{imap.FlagSeen}
	}
	data, err := c.c.UIDSearch(criteria, nil).Wait()
	if err != nil {
		return nil, false, err
	}
	uids := data.AllUIDs()
	slices.Sort(uids)
	first, last, more := pageRange(len(uids), opts)
	if last == 0 {
		return nil, false, nil
	}
	msgs, err := c.fetchSummaries(imap.UIDSetNum(uids[first-1 : last]...))
	return msgs, more, err
}

// pageRange returns the 1-based positions of a page counted from the newest of
// total messages; last is 0 when the page is empty.
func pageRange(total int, opts PageOptions) (first, last int, more bool) {
	last = total - opts.Offset
	if last <= 0 {
		return 0, 0, false
	}
	first = max(1, last-opts.Limit+1)
	return first, last, first > 1
}

func (c *Client) fetchSummaries(set imap.NumSet) ([]MessageSummary, error) {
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
			if from := m.Envelope.From; len(from) > 0 {
				s.FromName, s.FromAddress = from[0].Name, from[0].Addr()
			}
			for _, to := range m.Envelope.To {
				s.To = append(s.To, cmp.Or(to.Name, to.Addr()))
			}
		}
		for _, f := range m.Flags {
			s.Flags = append(s.Flags, string(f))
		}
		out = append(out, s)
	}
	slices.SortStableFunc(out, func(a, b MessageSummary) int { return cmp.Compare(b.UID, a.UID) })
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
	deleted := &imap.StoreFlags{Op: imap.StoreFlagsAdd, Silent: true, Flags: []imap.Flag{imap.FlagDeleted}}
	if _, err := c.c.Store(set, deleted, nil).Collect(); err != nil {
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
		// Without a known trash folder nothing is deleted: the caller has to ask.
		trash, err := c.SpecialFolder(KindTrash)
		if err != nil {
			return fmt.Errorf("not deleted: %w", err)
		}
		if !strings.EqualFold(trash, folder) {
			return c.Move(folder, uids, trash)
		}
	}
	if _, err := c.c.Select(folder, nil).Wait(); err != nil {
		return err
	}
	set := uidSet(uids)
	deleted := &imap.StoreFlags{Op: imap.StoreFlagsAdd, Silent: true, Flags: []imap.Flag{imap.FlagDeleted}}
	if _, err := c.c.Store(set, deleted, nil).Collect(); err != nil {
		return err
	}
	_, err := c.c.UIDExpunge(set).Collect()
	return err
}
