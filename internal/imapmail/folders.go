package imapmail

import (
	"fmt"
	"slices"
	"strings"

	"github.com/emersion/go-imap/v2"
)

// Purposes of folders, named like the well-known folders of Microsoft Graph.
const (
	KindInbox   = "inbox"
	KindDrafts  = "drafts"
	KindSent    = "sentitems"
	KindTrash   = "deleteditems"
	KindArchive = "archive"
	KindJunk    = "junkemail"
)

// Folder describes a mailbox.
type Folder struct {
	Name  string
	Attrs []imap.MailboxAttr
	Kind  string // one of the Kind constants, or "" for other folders
}

// Selectable reports whether the folder can hold messages. Some servers list
// folders that only group others.
func (f Folder) Selectable() bool {
	return !slices.Contains(f.Attrs, imap.MailboxAttrNoSelect) && !slices.Contains(f.Attrs, imap.MailboxAttrNonExistent)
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
	assignKinds(out)
	return out, nil
}

// folderKinds tells how folders with a purpose are recognised: by the
// attribute of the server, or by a usual name if no folder has it.
var folderKinds = []struct {
	kind  string
	attrs []imap.MailboxAttr
	names []string
}{
	{KindInbox, nil, []string{"INBOX"}},
	{KindDrafts, []imap.MailboxAttr{imap.MailboxAttrDrafts}, []string{"Drafts", "Entwürfe", "Brouillons"}},
	{KindSent, []imap.MailboxAttr{imap.MailboxAttrSent}, []string{"Sent", "Sent Items", "Sent Messages", "Sent Mail", "Gesendet"}},
	{KindTrash, []imap.MailboxAttr{imap.MailboxAttrTrash},
		[]string{"Trash", "Deleted Items", "Deleted Messages", "Papierkorb", "Corbeille", "Bin"}},
	{KindArchive, []imap.MailboxAttr{imap.MailboxAttrArchive, imap.MailboxAttrAll}, []string{"Archive", "All Mail"}},
	{KindJunk, []imap.MailboxAttr{imap.MailboxAttrJunk}, []string{"Junk", "Junk Email", "Junk Mail", "Spam"}},
}

func assignKinds(folders []Folder) {
	for _, k := range folderKinds {
		if f := findKind(folders, k.attrs, k.names); f != nil {
			f.Kind = k.kind
		}
	}
}

func findKind(folders []Folder, attrs []imap.MailboxAttr, names []string) *Folder {
	for _, attr := range attrs {
		for i := range folders {
			if slices.Contains(folders[i].Attrs, attr) {
				return &folders[i]
			}
		}
	}
	for _, name := range names {
		for i := range folders {
			own := folders[i].Name
			if len(own) > len("INBOX.") && strings.EqualFold(own[:len("INBOX")], "INBOX") && strings.ContainsAny(own[len("INBOX"):][:1], "./") {
				own = own[len("INBOX."):] // some servers keep all folders below the inbox
			}
			if folders[i].Kind == "" && strings.EqualFold(own, name) {
				return &folders[i]
			}
		}
	}
	return nil
}

// SpecialFolder returns the name of the folder with the given purpose.
func (c *Client) SpecialFolder(kind string) (string, error) {
	folders, err := c.Folders()
	if err != nil {
		return "", fmt.Errorf("list folders: %w", err)
	}
	for _, f := range folders {
		if f.Kind == kind {
			return f.Name, nil
		}
	}
	return "", fmt.Errorf("this account has no %s folder", kindNames[kind])
}

var kindNames = map[string]string{
	KindInbox: "inbox", KindDrafts: "drafts", KindSent: "sent mail", KindTrash: "trash", KindArchive: "archive", KindJunk: "junk mail",
}
