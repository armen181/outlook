package imapmail

import (
	"os"
	"outlookgo/internal/config"
	"outlookgo/internal/testutil"
	"strings"
	"testing"

	"github.com/emersion/go-imap/v2"
)

func TestBuildMIMEVariants(t *testing.T) {
	t.Run("bcc and html only", func(t *testing.T) {
		raw, err := BuildMIME(Outgoing{
			From:     "a@b.com",
			To:       []string{"c@d.com"},
			Bcc:      []string{"secret@d.com"},
			Subject:  "html only",
			HTMLBody: "<p>hi <b>there</b></p>",
		})
		if err != nil {
			t.Fatal(err)
		}
		s := string(raw)
		if strings.Contains(strings.ToLower(s), "bcc:") || strings.Contains(s, "secret@d.com") {
			t.Error("the blind-copy recipient is visible in the transmitted message")
		}
		if !strings.Contains(s, "hi there") {
			t.Error("plain-text alternative not derived from HTML")
		}
		parsed, err := ParseMessage(raw)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(parsed.HTML, "<b>there</b>") {
			t.Errorf("html = %q", parsed.HTML)
		}
	})

	t.Run("no body", func(t *testing.T) {
		raw, err := BuildMIME(Outgoing{From: "a@b.com", To: []string{"c@d.com"}, Subject: "empty"})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), "Subject: empty") {
			t.Error("subject missing")
		}
	})

	t.Run("invalid addresses", func(t *testing.T) {
		cases := []Outgoing{
			{From: "not-an-address", To: []string{"a@b.com"}},
			{From: "a@b.com", To: []string{"bad address"}},
			{From: "a@b.com", To: []string{"a@b.com"}, Cc: []string{"bad"}},
			{From: "a@b.com", To: []string{"a@b.com"}, Bcc: []string{"bad"}},
		}
		for i, msg := range cases {
			if _, err := BuildMIME(msg); err == nil {
				t.Errorf("case %d: expected address error", i)
			}
		}
	})
}

func TestSendWithoutAuth(t *testing.T) {
	f := testutil.NewFakeSMTP(t)
	host, port := f.Addr()
	acct := config.Account{Email: "alice@example.com", SMTPHost: host, SMTPPort: port}
	if err := Send(acct, Secret{}, Outgoing{From: "alice@example.com", To: []string{"bob@example.com"}, Subject: "no auth", TextBody: "body"}); err != nil {
		t.Fatalf("send: %v", err)
	}
	sub := f.Wait(t)
	if sub.AuthLine != "" {
		t.Errorf("unexpected auth: %q", sub.AuthLine)
	}
}

func TestFormatAddressesPlain(t *testing.T) {
	got := formatAddresses([]imap.Address{{Mailbox: "bob", Host: "example.com"}})
	if got != "bob@example.com" {
		t.Errorf("formatAddresses = %q", got)
	}
	got = formatAddresses([]imap.Address{{Name: "Bob", Mailbox: "bob", Host: "example.com"}})
	if got != "Bob <bob@example.com>" {
		t.Errorf("formatAddresses = %q", got)
	}
}

func TestSaveAttachmentsError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root: permission bits are not enforced")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	if _, err := SaveAttachments([]AttachmentInfo{{Filename: "x.txt", Data: []byte("x")}}, dir); err == nil {
		t.Fatal("expected write error")
	}
}

func TestAddressHelpers(t *testing.T) {
	addrs := addressesFromHeader(`Bob <bob@example.com>, carol@example.com, invalid`)
	if len(addrs) != 2 || addrs[0] != "bob@example.com" || addrs[1] != "carol@example.com" {
		t.Errorf("addressesFromHeader = %v", addrs)
	}
	self := dropAddress([]string{"me@x.com", "you@x.com"}, "ME@x.com")
	if len(self) != 1 || self[0] != "you@x.com" {
		t.Errorf("dropAddress = %v", self)
	}
	deduped := dedupeAddresses([]string{"a@x.com", "A@X.COM", "b@x.com"})
	if len(deduped) != 2 {
		t.Errorf("dedupeAddresses = %v", deduped)
	}
	if ensurePrefix("Re: hi", "Re: ") != "Re: hi" || ensurePrefix("hi", "Re: ") != "Re: hi" {
		t.Error("ensurePrefix failed")
	}
}

func TestBuildReplyAndForward(t *testing.T) {
	host, port := startTestIMAP(t)
	c := testConnect(t, host, port)
	uid := firstUID(t, c, "INBOX")

	reply, err := c.BuildReply("INBOX", uid, "alice@example.com", false, "thanks")
	if err != nil {
		t.Fatal(err)
	}
	if len(reply.To) != 1 || reply.To[0] != "bob@example.com" {
		t.Errorf("reply to = %v", reply.To)
	}
	if reply.Subject != "Re: Integration test" {
		t.Errorf("subject = %q", reply.Subject)
	}
	if reply.InReplyTo != "" && !strings.Contains(reply.InReplyTo, "@") {
		t.Errorf("in-reply-to = %q", reply.InReplyTo)
	}

	all, err := c.BuildReply("INBOX", uid, "alice@example.com", true, "team")
	if err != nil {
		t.Fatal(err)
	}
	for _, addr := range all.To {
		if strings.EqualFold(addr, "alice@example.com") {
			t.Errorf("reply-all must drop self: %v", all.To)
		}
	}

	fwd, err := c.BuildForward("INBOX", uid, "alice@example.com", []string{"carol@example.com"}, "fyi")
	if err != nil {
		t.Fatal(err)
	}
	if fwd.Subject != "Fwd: Integration test" {
		t.Errorf("subject = %q", fwd.Subject)
	}
	if !strings.Contains(fwd.TextBody, "Forwarded message") || !strings.Contains(fwd.TextBody, "Hello from the integration test.") {
		t.Errorf("forward body = %q", fwd.TextBody)
	}
}

func TestBuildReplyMissingUID(t *testing.T) {
	host, port := startTestIMAP(t)
	c := testConnect(t, host, port)
	if _, err := c.BuildReply("INBOX", 999, "alice@example.com", false, ""); err == nil {
		t.Fatal("expected error for missing UID")
	}
}
