package imapmail

import (
	"bytes"
	"crypto/tls"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"

	"outlookgo/internal/config"
	"outlookgo/internal/testutil"
)

var testCert tls.Certificate

// TestMain installs a trusted self-signed certificate for TLS tests before any
// test runs, since Go caches the system certificate pool per process.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "outlookgo-cert")
	if err != nil {
		panic(err)
	}
	cert, path, err := testutil.CertFor(dir)
	if err != nil {
		panic(err)
	}
	testCert = cert
	os.Setenv("SSL_CERT_FILE", path)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// startTLSIMAPServer starts an in-memory IMAP server behind TLS.
// implicit=true wraps the listener in TLS; otherwise STARTTLS is required.
func startTLSIMAPServer(t *testing.T, implicit bool) (host string, port int) {
	t.Helper()
	mem := imapmemserver.New()
	user := imapmemserver.NewUser("alice@example.com", "secret")
	if err := user.Create("INBOX", nil); err != nil {
		t.Fatal(err)
	}
	raw := []byte("From: Bob <bob@example.com>\r\nTo: alice@example.com\r\nSubject: TLS test\r\n" +
		"Date: Mon, 02 Jan 2006 15:04:05 -0700\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nsecure body\r\n")
	if _, err := user.Append("INBOX", testLiteral{bytes.NewReader(raw)}, &imap.AppendOptions{}); err != nil {
		t.Fatal(err)
	}
	mem.AddUser(user)

	tlsConfig := &tls.Config{Certificates: []tls.Certificate{testCert}}
	srv := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return mem.NewSession(), nil, nil
		},
		Caps:      imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapUIDPlus: {}, imap.CapMove: {}},
		TLSConfig: tlsConfig,
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if implicit {
		ln = tls.NewListener(ln, tlsConfig)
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

func TestConnectImplicitTLS(t *testing.T) {
	host, port := startTLSIMAPServer(t, true)
	acct := config.Account{Email: "alice@example.com", IMAPHost: host, IMAPPort: port}

	c, err := Connect(acct, Secret{Password: "secret"})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer c.Close()

	msgs, err := c.List("INBOX", 10)
	if err != nil || len(msgs) != 1 || msgs[0].Subject != "TLS test" {
		t.Fatalf("msgs = %+v err=%v", msgs, err)
	}
	msg, err := c.Read("INBOX", msgs[0].UID)
	if err != nil || msg.Text == "" {
		t.Fatalf("read = %+v err=%v", msg, err)
	}
}

func TestConnectStartTLS(t *testing.T) {
	host, port := startTLSIMAPServer(t, false)
	acct := config.Account{Email: "alice@example.com", IMAPHost: host, IMAPPort: port, StartTLS: true}

	c, err := Connect(acct, Secret{Password: "secret"})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer c.Close()

	msgs, err := c.List("INBOX", 10)
	if err != nil || len(msgs) != 1 {
		t.Fatalf("msgs = %+v err=%v", msgs, err)
	}
}

func TestConnectWrongPassword(t *testing.T) {
	host, port := startTLSIMAPServer(t, true)
	acct := config.Account{Email: "alice@example.com", IMAPHost: host, IMAPPort: port}
	if _, err := Connect(acct, Secret{Password: "wrong"}); err == nil {
		t.Fatal("expected login failure")
	}
}

func TestConnectUnreachable(t *testing.T) {
	acct := config.Account{Email: "alice@example.com", IMAPHost: "127.0.0.1", IMAPPort: 1}
	if _, err := Connect(acct, Secret{Password: "x"}); err == nil {
		t.Fatal("expected connection failure")
	}
}

func TestSendSMTPImplicitTLS(t *testing.T) {
	f := testutil.NewFakeSMTPTLS(t, testCert)
	host, port := f.Addr()
	acct := config.Account{
		Email:           "alice@example.com",
		SMTPHost:        host,
		SMTPPort:        port,
		SMTPImplicitTLS: true,
	}
	err := Send(acct, Secret{Password: "secret"}, Outgoing{
		From:     "alice@example.com",
		To:       []string{"bob@example.com"},
		Subject:  "TLS delivery",
		TextBody: "over tls",
	})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	sub := f.Wait(t)
	if !strings.Contains(string(sub.Data), "over tls") {
		t.Errorf("data = %q", sub.Data)
	}
}
