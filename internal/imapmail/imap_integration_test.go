package imapmail

import (
	"bytes"
	"crypto/tls"
	"net"
	"strconv"
	"strings"
	"testing"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"

	"outlookgo/internal/config"
)

type testLiteral struct{ r *bytes.Reader }

func (l testLiteral) Size() int64                { return l.r.Size() }
func (l testLiteral) Read(p []byte) (int, error) { return l.r.Read(p) }

// startTestIMAP boots an in-memory IMAP server with one message in INBOX.
func startTestIMAP(t *testing.T) (host string, port int) {
	t.Helper()
	return startTestIMAPOpts(t, nil, nil)
}

// startTestIMAPOpts boots an in-memory IMAP server with configurable capabilities
// and extra mailbox folders (with optional special-use attributes).
func startTestIMAPOpts(t *testing.T, caps imap.CapSet, folders map[string][]imap.MailboxAttr) (host string, port int) {
	t.Helper()
	if caps == nil {
		caps = imap.CapSet{
			imap.CapIMAP4rev1: {},
			imap.CapMove:      {},
			imap.CapUIDPlus:   {},
		}
	}
	mem := imapmemserver.New()
	user := imapmemserver.NewUser("alice@example.com", "secret")
	for name, attrs := range folders {
		var opts *imap.CreateOptions
		if len(attrs) > 0 {
			opts = &imap.CreateOptions{SpecialUse: attrs}
		}
		if err := user.Create(name, opts); err != nil {
			t.Fatal(err)
		}
	}
	if err := user.Create("INBOX", nil); err != nil {
		t.Fatal(err)
	}
	if err := user.Create("Archive", nil); err != nil {
		t.Fatal(err)
	}
	raw := []byte("From: Bob <bob@example.com>\r\n" +
		"To: alice@example.com\r\n" +
		"Subject: Integration test\r\n" +
		"Date: Mon, 02 Jan 2006 15:04:05 -0700\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n" +
		"\r\n" +
		"Hello from the integration test.\r\n")
	if _, err := user.Append("INBOX", testLiteral{bytes.NewReader(raw)}, &imap.AppendOptions{}); err != nil {
		t.Fatal(err)
	}
	mem.AddUser(user)

	srv := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return mem.NewSession(), nil, nil
		},
		Caps:         caps,
		InsecureAuth: true,
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() {
		_ = srv.Close()
		_ = ln.Close()
	})

	h, p, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	n, err := strconv.Atoi(p)
	if err != nil {
		t.Fatal(err)
	}
	return h, n
}

func TestIMAPEndToEnd(t *testing.T) {
	host, port := startTestIMAP(t)
	acct := config.Account{
		Email:      "alice@example.com",
		Protocol:   config.ProtocolIMAP,
		AuthMethod: config.AuthPassword,
		IMAPHost:   host,
		IMAPPort:   port,
	}

	c, err := connect(acct, Secret{Password: "secret"}, func(addr string, _ *tls.Config) (*imapclient.Client, error) {
		return imapclient.DialInsecure(addr, nil)
	})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer c.Close()

	folders, err := c.Folders()
	if err != nil {
		t.Fatalf("folders: %v", err)
	}
	names := map[string]bool{}
	for _, f := range folders {
		names[f.Name] = true
	}
	if !names["INBOX"] || !names["Archive"] {
		t.Fatalf("folders = %+v", folders)
	}

	msgs, err := c.List("INBOX", 10)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(msgs) != 1 || msgs[0].Subject != "Integration test" {
		t.Fatalf("messages = %+v", msgs)
	}
	uid := msgs[0].UID

	found, err := c.Search("INBOX", "integration", 10)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(found) != 1 {
		t.Fatalf("search results = %+v", found)
	}

	msg, err := c.Read("INBOX", uid)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if msg.Subject != "Integration test" || !strings.Contains(msg.Text, "Hello from the integration test") {
		t.Fatalf("parsed = %+v", msg)
	}
	if !strings.Contains(msg.From, "bob@example.com") {
		t.Fatalf("from = %q", msg.From)
	}

	if err := c.MarkSeen("INBOX", []uint32{uid}, true); err != nil {
		t.Fatalf("mark: %v", err)
	}
	msgs, err = c.List("INBOX", 10)
	if err != nil {
		t.Fatal(err)
	}
	seen := false
	for _, f := range msgs[0].Flags {
		if f == "\\Seen" {
			seen = true
		}
	}
	if !seen {
		t.Fatalf("\\Seen flag not set: %+v", msgs[0].Flags)
	}

	if err := c.Move("INBOX", []uint32{uid}, "Archive"); err != nil {
		t.Fatalf("move: %v", err)
	}
	archived, err := c.List("Archive", 10)
	if err != nil {
		t.Fatalf("list archive: %v", err)
	}
	if len(archived) != 1 || archived[0].Subject != "Integration test" {
		t.Fatalf("archive = %+v", archived)
	}
	inbox, err := c.List("INBOX", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(inbox) != 0 {
		t.Fatalf("inbox should be empty after move: %+v", inbox)
	}
}
