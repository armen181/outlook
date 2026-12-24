package main

import (
	"bytes"
	"crypto/tls"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"

	"outlookgo/internal/auth"
	"outlookgo/internal/config"
	"outlookgo/internal/testutil"
)

var cliTestCert tls.Certificate

// TestMain installs a trusted self-signed certificate for the IMAP CLI tests
// and a time zone in which mistakes with dates are visible: local midnight is
// not midnight in UTC.
func TestMain(m *testing.M) {
	time.Local = time.FixedZone("test", -5*3600)
	dir, err := os.MkdirTemp("", "outlookgo-cli-cert")
	if err != nil {
		panic(err)
	}
	cert, path, err := testutil.CertFor(dir)
	if err != nil {
		panic(err)
	}
	cliTestCert = cert
	os.Setenv("SSL_CERT_FILE", path)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

type imapLiteralReader struct{ r *bytes.Reader }

func (l imapLiteralReader) Size() int64                { return l.r.Size() }
func (l imapLiteralReader) Read(p []byte) (int, error) { return l.r.Read(p) }

func sampleMIMEMessage() []byte {
	return []byte("From: Bob <bob@example.com>\r\n" +
		"To: alice@example.com\r\n" +
		"Subject: CLI IMAP test\r\n" +
		"Date: Mon, 02 Jan 2006 15:04:05 -0700\r\n" +
		"Message-ID: <cli-test@example.com>\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: multipart/mixed; boundary=\"BOUND\"\r\n" +
		"\r\n" +
		"--BOUND\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n" +
		"\r\n" +
		"Hello from the IMAP CLI test.\r\n" +
		"--BOUND\r\n" +
		"Content-Type: text/plain; name=\"note.txt\"\r\n" +
		"Content-Disposition: attachment; filename=\"note.txt\"\r\n" +
		"\r\n" +
		"attached contents\r\n" +
		"--BOUND--\r\n")
}

// startCLIIMAP boots a TLS IMAP server and returns a configured account for it.
func startCLIIMAP(t *testing.T) config.Account {
	t.Helper()
	mem := imapmemserver.New()
	user := imapmemserver.NewUser("alice@example.com", "secret")
	for name, attrs := range map[string][]imap.MailboxAttr{
		"Archive": nil,
		"Trash":   {imap.MailboxAttrTrash},
	} {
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
	if _, err := user.Append("INBOX", imapLiteralReader{bytes.NewReader(sampleMIMEMessage())}, &imap.AppendOptions{}); err != nil {
		t.Fatal(err)
	}
	mem.AddUser(user)

	tlsConfig := &tls.Config{Certificates: []tls.Certificate{cliTestCert}}
	srv := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return mem.NewSession(), nil, nil
		},
		Caps:      imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapUIDPlus: {}, imap.CapMove: {}},
		TLSConfig: tlsConfig,
	})
	ln, err := tls.Listen("tcp", "127.0.0.1:0", tlsConfig)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() {
		_ = srv.Close()
		_ = ln.Close()
	})

	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(portStr)

	smtp := testutil.NewFakeSMTPTLS(t, cliTestCert)
	smtpHost, smtpPort := smtp.Addr()

	acct := config.Account{
		Name:            "imapdemo",
		Email:           "alice@example.com",
		Protocol:        config.ProtocolIMAP,
		AuthMethod:      config.AuthPassword,
		IMAPHost:        host,
		IMAPPort:        port,
		SMTPHost:        smtpHost,
		SMTPPort:        smtpPort,
		SMTPImplicitTLS: true,
	}
	seedAccount(t, acct)
	seedToken(t, acct)
	if err := auth.SaveToken(acct.Key(), &auth.Token{Password: "secret"}); err != nil {
		t.Fatal(err)
	}
	return acct
}

func TestIMAPCLIEndToEnd(t *testing.T) {
	testEnv(t)
	acct := startCLIIMAP(t)
	_ = acct

	t.Run("me", func(t *testing.T) {
		out, err := captureStdout(t, func() error { return cmdMe(nil) })
		if err != nil || !strings.Contains(out, "alice@example.com") || !strings.Contains(out, "imap") {
			t.Fatalf("out=%q err=%v", out, err)
		}
	})

	t.Run("folders", func(t *testing.T) {
		out, err := captureStdout(t, func() error { return cmdFolders(nil) })
		if err != nil || !strings.Contains(out, "INBOX") || !strings.Contains(out, "Archive") {
			t.Fatalf("out=%q err=%v", out, err)
		}
	})

	t.Run("list", func(t *testing.T) {
		out, err := captureStdout(t, func() error { return cmdList(nil) })
		if err != nil || !strings.Contains(out, "CLI IMAP test") || !strings.Contains(out, "bob@example.com") {
			t.Fatalf("out=%q err=%v", out, err)
		}
	})

	t.Run("list unread", func(t *testing.T) {
		list := func() string {
			out, err := captureStdout(t, func() error { return cmdList([]string{"--unread"}) })
			if err != nil {
				t.Fatal(err)
			}
			return out
		}
		if out := list(); !strings.Contains(out, "CLI IMAP test") {
			t.Fatalf("the unread message is missing: %q", out)
		}
		mark := func(args ...string) {
			if _, err := captureStdout(t, func() error { return cmdMark(args) }); err != nil {
				t.Fatal(err)
			}
		}
		mark("1")
		defer mark("1", "--unread")
		if out := list(); strings.Contains(out, "CLI IMAP test") {
			t.Errorf("--unread lists a message that was read: %q", out)
		}
	})

	t.Run("read", func(t *testing.T) {
		out, err := captureStdout(t, func() error { return cmdRead([]string{"1"}) })
		if err != nil || !strings.Contains(out, "Hello from the IMAP CLI test.") {
			t.Fatalf("out=%q err=%v", out, err)
		}
		if !strings.Contains(out, "note.txt") {
			t.Errorf("attachment not listed: %q", out)
		}
	})

	t.Run("search", func(t *testing.T) {
		out, err := captureStdout(t, func() error { return cmdSearch([]string{"Hello"}) })
		if err != nil || !strings.Contains(out, "CLI IMAP test") {
			t.Fatalf("out=%q err=%v", out, err)
		}
	})

	t.Run("attachments save", func(t *testing.T) {
		dir := t.TempDir()
		out, err := captureStdout(t, func() error { return cmdAttachments([]string{"1", "--save", dir}) })
		if err != nil {
			t.Fatalf("err=%v out=%q", err, out)
		}
		data, err := os.ReadFile(dir + "/note.txt")
		if err != nil || !strings.Contains(string(data), "attached contents") {
			t.Fatalf("saved = %q err=%v (out=%q)", data, err, out)
		}
	})

	t.Run("send", func(t *testing.T) {
		out, err := captureStdout(t, func() error {
			return cmdSend([]string{"--to", "bob@example.com", "--subject", "CLI send", "--body", "sent from cli"})
		})
		if err != nil || !strings.Contains(out, "sent") {
			t.Fatalf("out=%q err=%v", out, err)
		}
	})

	t.Run("reply and forward", func(t *testing.T) {
		out, err := captureStdout(t, func() error { return cmdReply([]string{"1", "--body", "thanks"}) })
		if err != nil || !strings.Contains(out, "Reply sent") {
			t.Fatalf("reply out=%q err=%v", out, err)
		}
		out, err = captureStdout(t, func() error { return cmdForward([]string{"1", "--to", "carol@example.com", "--body", "fyi"}) })
		if err != nil || !strings.Contains(out, "forwarded") {
			t.Fatalf("forward out=%q err=%v", out, err)
		}
	})

	t.Run("mark, move and delete", func(t *testing.T) {
		if _, err := captureStdout(t, func() error { return cmdMark([]string{"1"}) }); err != nil {
			t.Fatal(err)
		}
		out, _ := captureStdout(t, func() error { return cmdList(nil) })
		if !strings.Contains(out, "✓") {
			t.Errorf("message not marked read: %q", out)
		}
		if _, err := captureStdout(t, func() error { return cmdMark([]string{"1", "--unread"}) }); err != nil {
			t.Fatal(err)
		}
		if _, err := captureStdout(t, func() error { return cmdMove([]string{"1", "Archive"}) }); err != nil {
			t.Fatal(err)
		}
		out, _ = captureStdout(t, func() error { return cmdList([]string{"--folder", "Archive"}) })
		if !strings.Contains(out, "CLI IMAP test") {
			t.Errorf("message not in archive: %q", out)
		}
		if _, err := captureStdout(t, func() error { return cmdDelete([]string{"1", "--folder", "Archive"}) }); err != nil {
			t.Fatal(err)
		}
		out, _ = captureStdout(t, func() error { return cmdList([]string{"--folder", "Archive"}) })
		if strings.Contains(out, "CLI IMAP test") {
			t.Errorf("message still in archive: %q", out)
		}
	})
}

func TestIMAPCLIJSONAndPasswordErrors(t *testing.T) {
	testEnv(t)
	acct := startCLIIMAP(t)

	out, err := captureStdout(t, func() error { return cmdList([]string{"--json"}) })
	if err != nil || !strings.Contains(out, `"Subject": "CLI IMAP test"`) {
		t.Fatalf("json out=%q err=%v", out, err)
	}

	// Remove stored credentials: commands must fail with a helpful message.
	if err := auth.DeleteToken(acct.Key()); err != nil {
		t.Fatal(err)
	}
	if _, err := captureStdout(t, func() error { return cmdList(nil) }); err == nil || !strings.Contains(err.Error(), "no credentials stored") {
		t.Fatalf("err = %v", err)
	}
}
