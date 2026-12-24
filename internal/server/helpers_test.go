package server

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"outlookgo/internal/auth"
	"outlookgo/internal/config"
	"outlookgo/internal/testutil"
	"strconv"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
)

func jsonText(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func testConfigDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("OUTLOOKGO_CONFIG_DIR", dir)
	t.Setenv("OUTLOOKGO_NO_BROWSER", "1")
	return dir
}

func graphAccount() config.Account {
	return config.Account{
		Name: "work", Email: "alice@example.com", Protocol: config.ProtocolGraph,
		AuthMethod: config.AuthOAuth, Tenant: "consumers", Cloud: "public",
	}
}

func seedToken(t *testing.T, acct config.Account) {
	t.Helper()
	if err := auth.SaveToken(acct.Key(), &auth.Token{
		AccessToken: "TEST", RefreshToken: "R", ExpiresAt: time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
}

func newTestServer(t *testing.T, accounts ...config.Account) *Server {
	t.Helper()
	cfg := &config.Config{Accounts: accounts}
	if len(accounts) > 0 {
		cfg.DefaultAccount = accounts[0].Email
	}
	return New(cfg)
}

func doJSON(t *testing.T, h http.Handler, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rdr = bytes.NewReader(data)
	}
	req := httptest.NewRequest(method, path, rdr)
	req.Host = "127.0.0.1:8484"
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	var out map[string]any
	if rec.Body.Len() > 0 {
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
	}
	return rec.Code, out
}

// testHandler returns the server handler with the session token attached.
func testHandler(s *Server) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("X-Auth-Token", s.SessionToken())
		s.Handler().ServeHTTP(w, r)
	})
}

// doRawNoAuth issues a request without the session token (security tests).
func doRawNoAuth(t *testing.T, s *Server, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	req.Host = "127.0.0.1:8484"
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

func doRaw(t *testing.T, h http.Handler, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	req.Host = "127.0.0.1:8484"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

type literalReader struct{ r *bytes.Reader }

func (l literalReader) Size() int64 { return l.r.Size() }

func (l literalReader) Read(p []byte) (int, error) { return l.r.Read(p) }

func startIMAPServer(t *testing.T) (host string, port int) {
	t.Helper()
	mem := imapmemserver.New()
	user := imapmemserver.NewUser("bob@gmail.com", "app-password")
	for name, attrs := range map[string][]imap.MailboxAttr{
		"Archive": {imap.MailboxAttrArchive},
		"Junk":    {imap.MailboxAttrJunk},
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
	raw := []byte("From: Carol <carol@example.com>\r\n" +
		"To: bob@gmail.com\r\n" +
		"Subject: IMAP API test\r\n" +
		"Date: Mon, 02 Jan 2006 15:04:05 -0700\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: multipart/mixed; boundary=\"B\"\r\n" +
		"\r\n--B\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nhello from imap\r\n" +
		"--B\r\nContent-Type: text/plain; name=\"note.txt\"\r\nContent-Disposition: attachment; filename=\"note.txt\"\r\n\r\nfile body\r\n--B--\r\n")
	if _, err := user.Append("INBOX", literalReader{bytes.NewReader(raw)}, &imap.AppendOptions{}); err != nil {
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
	ln, err := tls.Listen("tcp", "127.0.0.1:0", tlsConfig)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() {
		_ = srv.Close()
		_ = ln.Close()
	})
	h, p, _ := net.SplitHostPort(ln.Addr().String())
	port, _ = strconv.Atoi(p)
	return h, port
}

func imapAccount(t *testing.T) (config.Account, *testutil.FakeSMTP) {
	t.Helper()
	host, port := startIMAPServer(t)
	smtp := testutil.NewFakeSMTPTLS(t, testCert)
	smtpHost, smtpPort := smtp.Addr()
	acct := config.Account{
		Name: "gmail", Email: "bob@gmail.com", Protocol: config.ProtocolIMAP, AuthMethod: config.AuthPassword,
		IMAPHost: host, IMAPPort: port,
		SMTPHost: smtpHost, SMTPPort: smtpPort, SMTPImplicitTLS: true,
	}
	if err := auth.SaveToken(acct.Key(), &auth.Token{Password: "app-password"}); err != nil {
		t.Fatal(err)
	}
	return acct, smtp
}
