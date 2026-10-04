package imapmail

import (
	"crypto/tls"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"outlookgo/internal/config"
	"outlookgo/internal/testutil"
)

func testConnect(t *testing.T, host string, port int) *Client {
	t.Helper()
	acct := config.Account{Email: "alice@example.com", IMAPHost: host, IMAPPort: port}
	c, err := connect(acct, Secret{Password: "secret"}, func(addr string, _ *tls.Config) (*imapclient.Client, error) {
		return imapclient.DialInsecure(addr, nil)
	})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(c.Close)
	return c
}

func firstUID(t *testing.T, c *Client, folder string) uint32 {
	t.Helper()
	msgs, err := c.List(folder, 10)
	if err != nil {
		t.Fatalf("list %s: %v", folder, err)
	}
	if len(msgs) == 0 {
		t.Fatalf("no messages in %s", folder)
	}
	return msgs[0].UID
}

func TestDeleteMovesToTrash(t *testing.T) {
	host, port := startTestIMAPOpts(t, nil, map[string][]imap.MailboxAttr{
		"Trash": {imap.MailboxAttrTrash},
	})
	c := testConnect(t, host, port)
	uid := firstUID(t, c, "INBOX")

	if err := c.Delete("INBOX", []uint32{uid}, false); err != nil {
		t.Fatalf("delete: %v", err)
	}
	inbox, _ := c.List("INBOX", 10)
	if len(inbox) != 0 {
		t.Errorf("inbox not empty: %+v", inbox)
	}
	trash, _ := c.List("Trash", 10)
	if len(trash) != 1 {
		t.Errorf("trash = %+v", trash)
	}
}

func TestDeletePermanent(t *testing.T) {
	host, port := startTestIMAP(t)
	c := testConnect(t, host, port)
	uid := firstUID(t, c, "INBOX")

	if err := c.Delete("INBOX", []uint32{uid}, true); err != nil {
		t.Fatalf("delete: %v", err)
	}
	inbox, _ := c.List("INBOX", 10)
	if len(inbox) != 0 {
		t.Errorf("inbox not empty: %+v", inbox)
	}
}

func TestDeleteFindsTrashByNameFallback(t *testing.T) {
	host, port := startTestIMAPOpts(t, nil, map[string][]imap.MailboxAttr{
		"Deleted Items": nil, // no special-use attribute; found by name
	})
	c := testConnect(t, host, port)
	uid := firstUID(t, c, "INBOX")

	if err := c.Delete("INBOX", []uint32{uid}, false); err != nil {
		t.Fatalf("delete: %v", err)
	}
	moved, err := c.List("Deleted Items", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(moved) != 1 {
		t.Errorf("deleted items = %+v", moved)
	}
}

func TestMoveFallbackWithoutMoveCapability(t *testing.T) {
	caps := imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapUIDPlus: {}}
	host, port := startTestIMAPOpts(t, caps, nil)
	c := testConnect(t, host, port)
	uid := firstUID(t, c, "INBOX")

	if err := c.Move("INBOX", []uint32{uid}, "Archive"); err != nil {
		t.Fatalf("move: %v", err)
	}
	archived, _ := c.List("Archive", 10)
	if len(archived) != 1 {
		t.Errorf("archive = %+v", archived)
	}
	inbox, _ := c.List("INBOX", 10)
	if len(inbox) != 0 {
		t.Errorf("inbox = %+v", inbox)
	}
}

func TestSpecialFolders(t *testing.T) {
	host, port := startTestIMAPOpts(t, nil, map[string][]imap.MailboxAttr{
		"Trash":     {imap.MailboxAttrTrash},
		"Sent":      {imap.MailboxAttrSent},
		"Drafts":    {imap.MailboxAttrDrafts},
		"Junk Mail": {imap.MailboxAttrJunk},
	})
	c := testConnect(t, host, port)
	drafts, sent, trash := c.SpecialFolders()
	if drafts != "Drafts" || sent != "Sent" || trash != "Trash" {
		t.Errorf("special folders = %q %q %q", drafts, sent, trash)
	}
}

func TestReadMissingUID(t *testing.T) {
	host, port := startTestIMAP(t)
	c := testConnect(t, host, port)
	if _, err := c.Read("INBOX", 999); err == nil {
		t.Fatal("expected error for missing UID")
	}
}

func TestListEmptyFolder(t *testing.T) {
	host, port := startTestIMAP(t)
	c := testConnect(t, host, port)
	msgs, err := c.List("Archive", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 0 {
		t.Errorf("archive = %+v", msgs)
	}
}

func TestSearchNoResults(t *testing.T) {
	host, port := startTestIMAP(t)
	c := testConnect(t, host, port)
	msgs, err := c.Search("INBOX", "zzz-not-present-zzz", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 0 {
		t.Errorf("results = %+v", msgs)
	}
}

func TestSaveAttachments(t *testing.T) {
	dir := t.TempDir()
	atts := []AttachmentInfo{
		{Filename: "one.txt", ContentType: "text/plain", Data: []byte("1")},
		{Filename: "", ContentType: "application/octet-stream", Data: []byte("2")},
	}
	saved, err := SaveAttachments(atts, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved) != 2 {
		t.Fatalf("saved = %v", saved)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "one.txt")); err != nil || string(data) != "1" {
		t.Errorf("one.txt = %q err=%v", data, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "attachment-2")); err != nil {
		t.Errorf("generated name missing: %v", err)
	}
}

func TestStripHTML(t *testing.T) {
	got := stripHTML("<p>Hello <b>world</b></p>\n<div>second</div>")
	if strings.Contains(got, "<") || !strings.Contains(got, "Hello") || !strings.Contains(got, "second") {
		t.Errorf("stripHTML = %q", got)
	}
}

func TestUIDSet(t *testing.T) {
	set := uidSet([]uint32{3, 5})
	if len(set) != 2 || set[0].Start != 3 || set[1].Stop != 5 {
		t.Errorf("set = %+v", set)
	}
}

func TestXOAuth2ClientPayload(t *testing.T) {
	c := &xoauth2Client{Username: "u@example.com", Token: "TOK"}
	mech, ir, err := c.Start()
	if err != nil || mech != "XOAUTH2" {
		t.Fatalf("mech = %q err = %v", mech, err)
	}
	want := "user=u@example.com\x01auth=Bearer TOK\x01\x01"
	if string(ir) != want {
		t.Errorf("payload = %q", ir)
	}
	if _, err := c.Next([]byte("challenge")); err == nil {
		t.Error("Next should fail on server challenge")
	}
}

func TestXOAuth2SMTPPayload(t *testing.T) {
	a := &xoauth2SMTP{username: "u@example.com", token: "TOK"}
	mech, ir, err := a.Start(nil)
	if err != nil || mech != "XOAUTH2" {
		t.Fatalf("mech = %q err = %v", mech, err)
	}
	if string(ir) != "user=u@example.com\x01auth=Bearer TOK\x01\x01" {
		t.Errorf("payload = %q", ir)
	}
	if _, err := a.Next([]byte("err"), true); err == nil {
		t.Error("Next(more=true) should error")
	}
	if _, err := a.Next(nil, false); err != nil {
		t.Errorf("Next(false) = %v", err)
	}
}

func TestSendWithPassword(t *testing.T) {
	f := testutil.NewFakeSMTP(t)
	host, port := f.Addr()
	acct := config.Account{Email: "alice@example.com", SMTPHost: host, SMTPPort: port}
	err := Send(acct, Secret{Password: "secret"}, Outgoing{
		From:        "alice@example.com",
		To:          []string{"bob@example.com"},
		Cc:          []string{"carol@example.com"},
		Subject:     "SMTP test",
		TextBody:    "hello via smtp",
		Attachments: []OutgoingAttachment{{Filename: "note.txt", ContentType: "text/plain", Data: []byte("attached")}},
	})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	sub := f.Wait(t)

	if sub.From != "alice@example.com" {
		t.Errorf("from = %q", sub.From)
	}
	if len(sub.Rcpt) != 2 || sub.Rcpt[0] != "bob@example.com" || sub.Rcpt[1] != "carol@example.com" {
		t.Errorf("rcpt = %v", sub.Rcpt)
	}
	if !strings.Contains(string(sub.Data), "Subject: SMTP test") || !strings.Contains(string(sub.Data), "hello via smtp") {
		t.Errorf("data = %q", sub.Data)
	}
	if !strings.Contains(string(sub.Data), "note.txt") {
		t.Errorf("attachment missing from data")
	}
	if !strings.HasPrefix(sub.AuthLine, "AUTH PLAIN ") {
		t.Fatalf("auth line = %q", sub.AuthLine)
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(sub.AuthLine, "AUTH PLAIN "))
	if err != nil || string(decoded) != "\x00alice@example.com\x00secret" {
		t.Errorf("plain auth payload = %q err=%v", decoded, err)
	}
}

func TestSendWithXOAUTH2(t *testing.T) {
	f := testutil.NewFakeSMTP(t)
	host, port := f.Addr()
	acct := config.Account{Email: "alice@example.com", SMTPHost: host, SMTPPort: port}
	err := Send(acct, Secret{AccessToken: "TOKEN123"}, Outgoing{
		From:     "alice@example.com",
		To:       []string{"bob@example.com"},
		Subject:  "OAuth test",
		TextBody: "body",
	})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	sub := f.Wait(t)

	if !strings.HasPrefix(sub.AuthLine, "AUTH XOAUTH2 ") {
		t.Fatalf("auth line = %q", sub.AuthLine)
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(sub.AuthLine, "AUTH XOAUTH2 "))
	if err != nil {
		t.Fatal(err)
	}
	want := "user=alice@example.com\x01auth=Bearer TOKEN123\x01\x01"
	if string(decoded) != want {
		t.Errorf("xoauth2 payload = %q", decoded)
	}
}
