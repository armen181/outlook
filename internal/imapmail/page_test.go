package imapmail

import (
	"fmt"
	"net"
	"outlookgo/internal/config"
	"outlookgo/internal/testutil"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
)

func TestListPage(t *testing.T) {
	host, port := startTestIMAPOpts(t, imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapUIDPlus: {}}, map[string][]imap.MailboxAttr{"Many": nil})
	c := testConnect(t, host, port)
	defer c.Close()
	for i := 1; i <= 5; i++ {
		raw := []byte(fmt.Sprintf("From: a@b.c\r\nSubject: S%d\r\n\r\nneedle\r\n", i))
		w := c.c.Append("Many", int64(len(raw)), nil)
		if _, err := w.Write(raw); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Wait(); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.MarkSeen("Many", []uint32{2, 4}, true); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		opts PageOptions
		want string
		more bool
	}{
		{"first page", PageOptions{Limit: 2}, "S5 S4", true},
		{"second page", PageOptions{Limit: 2, Offset: 2}, "S3 S2", true},
		{"last page", PageOptions{Limit: 2, Offset: 4}, "S1", false},
		{"past the end", PageOptions{Limit: 2, Offset: 9}, "", false},
		{"exact fit", PageOptions{Limit: 5}, "S5 S4 S3 S2 S1", false},
		{"unread only", PageOptions{Limit: 2, Unread: true}, "S5 S3", true},
		{"unread, second page", PageOptions{Limit: 2, Offset: 2, Unread: true}, "S1", false},
		{"search", PageOptions{Limit: 3, Query: "needle"}, "S5 S4 S3", true},
		{"search without match", PageOptions{Limit: 3, Query: "absent"}, "", false},
	} {
		msgs, more, err := c.ListPage("Many", tc.opts)
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		var got []string
		for _, m := range msgs {
			got = append(got, m.Subject)
		}
		if strings.Join(got, " ") != tc.want || more != tc.more {
			t.Errorf("%s: got %v (more %v), want %s (more %v)", tc.name, got, more, tc.want, tc.more)
		}
	}
}

func TestSendUsesPlainEnvelopeAddresses(t *testing.T) {
	f := testutil.NewFakeSMTP(t)
	host, port := f.Addr()
	acct := config.Account{Email: "alice@example.com", SMTPHost: host, SMTPPort: port}
	err := Send(acct, Secret{}, Outgoing{
		From: "Alice <alice@example.com>", To: []string{"Bob B. <bob@example.com>"}, Cc: []string{"BOB@example.com"}, Bcc: []string{"Eve <eve@example.com>"}, Subject: "x", TextBody: "x",
	})
	if err != nil {
		t.Fatal(err)
	}
	sub := f.Wait(t)
	if sub.From != "alice@example.com" || strings.Join(sub.Rcpt, ",") != "bob@example.com,eve@example.com" {
		t.Errorf("envelope from %q to %v", sub.From, sub.Rcpt)
	}
	if strings.Contains(string(sub.Data), "eve@example.com") {
		t.Error("Bcc recipient leaked into the message")
	}
}

func TestSendRejectsBadMessageBeforeConnecting(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	connected := make(chan struct{}, 1)
	go func() {
		if conn, err := ln.Accept(); err == nil {
			connected <- struct{}{}
			_ = conn.Close()
		}
	}()
	acct := config.Account{Email: "a@b.c", SMTPHost: "127.0.0.1", SMTPPort: ln.Addr().(*net.TCPAddr).Port}
	if err := Send(acct, Secret{}, Outgoing{From: "a@b.c", To: []string{"not an address"}}); err == nil || !strings.Contains(err.Error(), "not an address") {
		t.Errorf("err = %v, want the bad address named", err)
	}
	select {
	case <-connected:
		t.Error("connected although the message cannot be sent")
	default:
	}
}

func TestSendGivesUpOnSilentServer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close() // accepts connections in the backlog but never answers
	orig := smtpTimeout
	smtpTimeout = 100 * time.Millisecond
	defer func() { smtpTimeout = orig }()
	acct := config.Account{Email: "a@b.c", SMTPHost: "127.0.0.1", SMTPPort: ln.Addr().(*net.TCPAddr).Port}
	done := make(chan error, 1)
	go func() { done <- Send(acct, Secret{}, Outgoing{From: "a@b.c", To: []string{"b@b.c"}, TextBody: "x"}) }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("expected a timeout error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("send hangs on a silent server")
	}
}
