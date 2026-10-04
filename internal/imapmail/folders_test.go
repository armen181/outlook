package imapmail

import (
	"outlookgo/internal/config"
	"testing"

	"github.com/emersion/go-imap/v2"
)

func TestUsernameFor(t *testing.T) {
	if got := usernameFor(config.Account{Email: "e@x.com", Username: "override"}); got != "override" {
		t.Errorf("username = %q", got)
	}
	if got := usernameFor(config.Account{Email: "e@x.com"}); got != "e@x.com" {
		t.Errorf("username = %q", got)
	}
}

func TestDeleteWithoutTrashExpunges(t *testing.T) {
	host, port := startTestIMAP(t) // no Trash folder exists
	c := testConnect(t, host, port)
	uid := firstUID(t, c, "INBOX")

	if err := c.Delete("INBOX", []uint32{uid}, false); err != nil {
		t.Fatalf("delete: %v", err)
	}
	inbox, _ := c.List("INBOX", 10)
	if len(inbox) != 0 {
		t.Errorf("inbox = %+v", inbox)
	}
}

func TestMarkUnseen(t *testing.T) {
	host, port := startTestIMAP(t)
	c := testConnect(t, host, port)
	uid := firstUID(t, c, "INBOX")

	if err := c.MarkSeen("INBOX", []uint32{uid}, true); err != nil {
		t.Fatal(err)
	}
	if err := c.MarkSeen("INBOX", []uint32{uid}, false); err != nil {
		t.Fatal(err)
	}
	msgs, err := c.List("INBOX", 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range msgs[0].Flags {
		if f == "\\Seen" {
			t.Errorf("flag not cleared: %+v", msgs[0].Flags)
		}
	}
}

func TestSpecialFoldersEmpty(t *testing.T) {
	host, port := startTestIMAP(t)
	c := testConnect(t, host, port)
	drafts, sent, trash := c.SpecialFolders()
	if drafts != "" || sent != "" || trash != "" {
		t.Errorf("expected no special folders, got %q %q %q", drafts, sent, trash)
	}
}

func TestMoveFallbackCopyError(t *testing.T) {
	caps := imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapUIDPlus: {}} // no MOVE
	host, port := startTestIMAPOpts(t, caps, nil)
	c := testConnect(t, host, port)
	uid := firstUID(t, c, "INBOX")

	if err := c.Move("INBOX", []uint32{uid}, "NoSuchFolder"); err == nil {
		t.Fatal("expected COPY failure for a missing destination")
	}
}

func TestMarkSeenMissingFolder(t *testing.T) {
	host, port := startTestIMAP(t)
	c := testConnect(t, host, port)
	if err := c.MarkSeen("NoSuchFolder", []uint32{1}, true); err == nil {
		t.Fatal("expected select failure")
	}
}

func TestSearchLimitTrim(t *testing.T) {
	host, port := startTestIMAP(t)
	c := testConnect(t, host, port)

	// Add two more matching messages.
	for i := 0; i < 2; i++ {
		raw := []byte("From: bob@example.com\r\nTo: alice@example.com\r\nSubject: Integration test\r\n\r\nbody\r\n")
		cmd := c.c.Append("INBOX", int64(len(raw)), &imap.AppendOptions{})
		if _, err := cmd.Write(raw); err != nil {
			t.Fatal(err)
		}
		if err := cmd.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := cmd.Wait(); err != nil {
			t.Fatal(err)
		}
	}
	msgs, err := c.Search("INBOX", "Integration", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 {
		t.Fatalf("expected limit trim to 1, got %d", len(msgs))
	}
}
