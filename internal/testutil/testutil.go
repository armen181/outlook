// Package testutil provides helpers shared by tests: self-signed certificates
// and a minimal SMTP server. It is imported only from _test files.
package testutil

import (
	"bufio"
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Cert generates a self-signed certificate valid for 127.0.0.1 and localhost
// and returns the certificate plus a PEM file path that can be exported as
// SSL_CERT_FILE so Go's TLS stack trusts it.
func Cert(t testing.TB) (tls.Certificate, string) {
	t.Helper()
	cert, path, err := CertFor(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return cert, path
}

// CertFor is Cert without a testing.TB, for use from TestMain.
func CertFor(dir string) (tls.Certificate, string, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: "outlookgo-test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
		DNSNames:     []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	path := filepath.Join(dir, "test-cert.pem")
	if err := os.WriteFile(path, certPEM, 0o600); err != nil {
		return tls.Certificate{}, "", err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	return cert, path, nil
}

// Submission is a captured SMTP transaction.
type Submission struct {
	AuthLine string
	From     string
	Rcpt     []string
	Data     []byte
}

// FakeSMTP is a minimal SMTP server for tests.
type FakeSMTP struct {
	ln   net.Listener
	done chan Submission

	mu       sync.Mutex
	authLine string
	from     string
	rcpt     []string
	data     []byte
}

// NewFakeSMTP starts a plaintext SMTP server (auth advertised, no STARTTLS).
func NewFakeSMTP(t testing.TB) *FakeSMTP {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &FakeSMTP{ln: ln, done: make(chan Submission, 1)}
	go f.serve()
	t.Cleanup(func() { _ = ln.Close() })
	return f
}

// NewFakeSMTPTLS starts an implicit-TLS SMTP server (port 465 style; real port
// comes from Addr and may differ).
func NewFakeSMTPTLS(t testing.TB, cert tls.Certificate) *FakeSMTP {
	t.Helper()
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatal(err)
	}
	f := &FakeSMTP{ln: ln, done: make(chan Submission, 1)}
	go f.serve()
	t.Cleanup(func() { _ = ln.Close() })
	return f
}

// Addr returns the host and port the server listens on.
func (f *FakeSMTP) Addr() (string, int) {
	host, portStr, _ := net.SplitHostPort(f.ln.Addr().String())
	var port int
	fmt.Sscanf(portStr, "%d", &port)
	return host, port
}

// Wait blocks until a submission arrives and returns it.
func (f *FakeSMTP) Wait(t testing.TB) Submission {
	t.Helper()
	select {
	case s := <-f.done:
		return s
	case <-time.After(5 * time.Second):
		t.Fatal("smtp submission timed out")
		return Submission{}
	}
}

func (f *FakeSMTP) serve() {
	for {
		conn, err := f.ln.Accept()
		if err != nil {
			return
		}
		go f.handle(conn)
	}
}

func (f *FakeSMTP) handle(conn net.Conn) {
	defer conn.Close()
	br := bufio.NewReader(conn)
	send := func(s string) { _, _ = fmt.Fprintf(conn, "%s\r\n", s) }
	send("220 fake ESMTP ready")

	var (
		inData  bool
		dataBuf bytes.Buffer
	)
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		if inData {
			if line == "." {
				inData = false
				f.mu.Lock()
				f.data = append([]byte(nil), dataBuf.Bytes()...)
				sub := Submission{AuthLine: f.authLine, From: f.from, Rcpt: append([]string(nil), f.rcpt...), Data: f.data}
				// Reset per-transaction state for the next message.
				f.from, f.rcpt, f.data = "", nil, nil
				f.mu.Unlock()
				send("250 2.0.0 queued")
				select {
				case f.done <- sub:
				default:
				}
				continue
			}
			dataBuf.WriteString(line + "\n")
			continue
		}
		upper := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
			send("250-fake")
			send("250-AUTH PLAIN XOAUTH2")
			send("250 SIZE 20971520")
		case strings.HasPrefix(upper, "AUTH "):
			f.mu.Lock()
			f.authLine = line
			f.mu.Unlock()
			send("235 2.7.0 accepted")
		case strings.HasPrefix(upper, "MAIL FROM:"):
			f.mu.Lock()
			f.from = strings.Trim(line[len("MAIL FROM:"):], "<>")
			f.mu.Unlock()
			send("250 2.1.0 ok")
		case strings.HasPrefix(upper, "RCPT TO:"):
			f.mu.Lock()
			f.rcpt = append(f.rcpt, strings.Trim(line[len("RCPT TO:"):], "<>"))
			f.mu.Unlock()
			send("250 2.1.5 ok")
		case upper == "DATA":
			dataBuf.Reset()
			inData = true
			send("354 End data with <CR><LF>.<CR><LF>")
		case upper == "RSET":
			send("250 2.0.0 ok")
		case upper == "QUIT":
			send("221 2.0.0 bye")
			return
		default:
			send("250 2.0.0 ok")
		}
	}
}

// WaitFor polls cond until it reports true or the timeout elapses, then fails
// the test with description. It replaces fixed sleeps in asynchronous tests.
func WaitFor(t *testing.T, timeout time.Duration, description string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(pollInterval)
	}
	if !cond() {
		t.Fatalf("timed out after %s waiting for %s", timeout, description)
	}
}

// pollInterval is how often WaitFor re-checks a condition.
const pollInterval = 15 * time.Millisecond
