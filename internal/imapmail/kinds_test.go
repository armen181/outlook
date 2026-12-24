package imapmail

import (
	"strings"
	"testing"

	"github.com/emersion/go-imap/v2"
)

func TestFolderKinds(t *testing.T) {
	folder := func(name string, attrs ...imap.MailboxAttr) Folder { return Folder{Name: name, Attrs: attrs} }
	tests := []struct {
		name    string
		folders []Folder
		want    string
	}{
		{"attributes", []Folder{
			folder("INBOX"), folder("[Gmail]/All Mail", imap.MailboxAttrAll), folder("[Gmail]/Papierkorb", imap.MailboxAttrTrash),
			folder("[Gmail]/Gesendet", imap.MailboxAttrSent), folder("Entwurf", imap.MailboxAttrDrafts), folder("Werbung", imap.MailboxAttrJunk),
		}, "inbox archive deleteditems sentitems drafts junkemail"},
		{"names", []Folder{
			folder("inbox"), folder("Sent Items"), folder("INBOX.Trash"), folder("INBOX/Drafts"), folder("spam"), folder("Projects"),
		}, "inbox sentitems deleteditems drafts junkemail -"},
		{"an attribute wins over a name", []Folder{
			folder("Trash"), folder("Papierkorb", imap.MailboxAttrTrash),
		}, "- deleteditems"},
		{"one folder per kind", []Folder{folder("Sent"), folder("Sent Items"), folder("Projects/Trash")}, "sentitems - -"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assignKinds(tt.folders)
			var got []string
			for _, f := range tt.folders {
				kind := f.Kind
				if kind == "" {
					kind = "-"
				}
				got = append(got, kind)
			}
			if strings.Join(got, " ") != tt.want {
				t.Errorf("kinds = %v, want %s", got, tt.want)
			}
		})
	}
}

// Deleting for good needs an explicit request, also when there is no trash.
func TestDeleteWithoutTrashKeepsTheMessage(t *testing.T) {
	host, port := startTestIMAPOpts(t, imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapUIDPlus: {}, imap.CapMove: {}}, nil)
	c := testConnect(t, host, port)
	defer c.Close()
	uid := firstUID(t, c, "INBOX")
	if err := c.Delete("INBOX", []uint32{uid}, false); err == nil {
		t.Error("want an error: the message cannot be moved to a trash folder")
	}
	if msgs, err := c.List("INBOX", 5); err != nil || len(msgs) != 1 {
		t.Fatalf("messages = %v, %v; want the message to be kept", msgs, err)
	}
	if err := c.Delete("INBOX", []uint32{uid}, true); err != nil {
		t.Fatal(err)
	}
	if msgs, err := c.List("INBOX", 5); err != nil || len(msgs) != 0 {
		t.Errorf("messages = %v, %v; want none after deleting permanently", msgs, err)
	}
}
