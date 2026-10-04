package testutil

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net"
	"net/smtp"
	"os"
	"strings"
	"testing"
	"time"
)

func TestCertFor(t *testing.T) {
	dir := t.TempDir()
	cert, path, err := CertFor(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cert.Certificate) == 0 {
		t.Fatal("no certificate DER")
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	foundIP := false
	for _, ip := range leaf.IPAddresses {
		if ip.Equal(net.ParseIP("127.0.0.1")) {
			foundIP = true
		}
	}
	if !foundIP {
		t.Error("certificate is missing the 127.0.0.1 SAN")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "CERTIFICATE" {
		t.Fatalf("bad PEM: %v", block)
	}
}

func TestFakeSMTPTransaction(t *testing.T) {
	f := NewFakeSMTP(t)
	host, port := f.Addr()
	client, err := smtp.Dial(net.JoinHostPort(host, itoa(port)))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	if err := client.Auth(smtp.PlainAuth("", "u@x.com", "pw", host)); err != nil {
		t.Fatal(err)
	}
	if err := client.Mail("a@b.com"); err != nil {
		t.Fatal(err)
	}
	if err := client.Rcpt("c@d.com"); err != nil {
		t.Fatal(err)
	}
	wc, err := client.Data()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wc.Write([]byte("Subject: hi\r\n\r\nbody\r\n")); err != nil {
		t.Fatal(err)
	}
	if err := wc.Close(); err != nil {
		t.Fatal(err)
	}
	if err := client.Quit(); err != nil {
		t.Fatal(err)
	}

	sub := f.Wait(t)
	if sub.From != "a@b.com" || len(sub.Rcpt) != 1 || sub.Rcpt[0] != "c@d.com" {
		t.Errorf("submission = %+v", sub)
	}
	if !strings.Contains(string(sub.Data), "Subject: hi") {
		t.Errorf("data = %q", sub.Data)
	}
	if !strings.HasPrefix(sub.AuthLine, "AUTH PLAIN ") {
		t.Errorf("auth line = %q", sub.AuthLine)
	}
}

func TestFakeSMTPTLS(t *testing.T) {
	cert, _ := Cert(t)
	f := NewFakeSMTPTLS(t, cert)
	host, port := f.Addr()

	conn, err := tls.Dial("tcp", net.JoinHostPort(host, itoa(port)), &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	buf := make([]byte, 256)
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	n, err := conn.Read(buf)
	if err != nil || !strings.HasPrefix(string(buf[:n]), "220") {
		t.Fatalf("greeting = %q err=%v", buf[:n], err)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [12]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
