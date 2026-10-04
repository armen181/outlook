package imapmail

import "github.com/emersion/go-imap/v2"

// Folder describes a mailbox.
type Folder struct {
	Name  string
	Attrs []imap.MailboxAttr
}

// Folders lists all mailboxes.
func (c *Client) Folders() ([]Folder, error) {
	list, err := c.c.List("", "*", nil).Collect()
	if err != nil {
		return nil, err
	}
	out := make([]Folder, 0, len(list))
	for _, l := range list {
		out = append(out, Folder{Name: l.Mailbox, Attrs: l.Attrs})
	}
	return out, nil
}

// findFolder locates a special-use mailbox (e.g. \Trash); falls back to candidate names.
func (c *Client) findFolder(attr imap.MailboxAttr, candidates ...string) string {
	if list, err := c.c.List("", "*", nil).Collect(); err == nil {
		for _, l := range list {
			for _, a := range l.Attrs {
				if a == attr {
					return l.Mailbox
				}
			}
		}
	}
	for _, name := range candidates {
		for _, prefix := range []string{"", "INBOX."} {
			mb := prefix + name
			if data, err := c.c.Status(mb, &imap.StatusOptions{NumMessages: true}).Wait(); err == nil && data != nil {
				return mb
			}
		}
	}
	return ""
}

// SpecialFolders reports the resolved Drafts/Sent/Trash mailbox names.
func (c *Client) SpecialFolders() (drafts, sent, trash string) {
	drafts = c.findFolder(imap.MailboxAttrDrafts, "Drafts", "Entwürfe", "Brouillons")
	sent = c.findFolder(imap.MailboxAttrSent, "Sent", "Sent Items", "Sent Messages", "Gesendet")
	trash = c.findFolder(imap.MailboxAttrTrash, "Trash", "Deleted Items", "Deleted Messages")
	return
}
