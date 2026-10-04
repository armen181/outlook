package imapmail

import (
	"strings"
	"testing"
)

func TestBuildAndParseRoundTrip(t *testing.T) {
	msg := Outgoing{
		From:      "sender@example.com",
		To:        []string{"alice@example.com", "Bob <bob@example.com>"},
		Cc:        []string{"carol@example.com"},
		Subject:   "Hello world",
		TextBody:  "This is the plain text body.",
		HTMLBody:  "<p>This is the <b>HTML</b> body.</p>",
		InReplyTo: "original-id@example.com",
		Attachments: []OutgoingAttachment{
			{Filename: "notes.txt", ContentType: "text/plain", Data: []byte("attachment content")},
		},
	}

	raw, err := BuildMIME(msg)
	if err != nil {
		t.Fatalf("BuildMIME: %v", err)
	}

	s := string(raw)
	if !strings.Contains(s, "Subject: Hello world") {
		t.Error("missing subject header")
	}
	if !strings.Contains(s, "In-Reply-To: <original-id@example.com>") {
		t.Error("missing In-Reply-To header")
	}

	parsed, err := ParseMessage(raw)
	if err != nil {
		t.Fatalf("ParseMessage: %v", err)
	}
	if parsed.Subject != "Hello world" {
		t.Errorf("subject = %q", parsed.Subject)
	}
	if !strings.Contains(parsed.From, "sender@example.com") {
		t.Errorf("from = %q", parsed.From)
	}
	if !strings.Contains(parsed.To, "alice@example.com") || !strings.Contains(parsed.To, "bob@example.com") {
		t.Errorf("to = %q", parsed.To)
	}
	if !strings.Contains(parsed.Text, "plain text body") {
		t.Errorf("text = %q", parsed.Text)
	}
	if !strings.Contains(parsed.HTML, "<b>HTML</b>") {
		t.Errorf("html = %q", parsed.HTML)
	}
	if len(parsed.Attachments) != 1 {
		t.Fatalf("attachments = %d", len(parsed.Attachments))
	}
	att := parsed.Attachments[0]
	if att.Filename != "notes.txt" || string(att.Data) != "attachment content" {
		t.Errorf("attachment = %+v", att)
	}
}

func TestBuildMIMEInvalidAddress(t *testing.T) {
	_, err := BuildMIME(Outgoing{From: "not an address", To: []string{"a@b.com"}, Subject: "x"})
	if err == nil {
		t.Fatal("expected error for invalid From address")
	}
}

func TestParseMessageMultipartAlternative(t *testing.T) {
	raw := []byte("From: a@b.com\r\n" +
		"To: c@d.com\r\n" +
		"Subject: Test\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: multipart/alternative; boundary=\"XX\"\r\n" +
		"\r\n" +
		"--XX\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n" +
		"\r\n" +
		"plain body\r\n" +
		"--XX\r\n" +
		"Content-Type: text/html; charset=utf-8\r\n" +
		"\r\n" +
		"<p>html body</p>\r\n" +
		"--XX--\r\n")
	parsed, err := ParseMessage(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(parsed.Text, "plain body") {
		t.Errorf("text = %q", parsed.Text)
	}
	if !strings.Contains(parsed.HTML, "html body") {
		t.Errorf("html = %q", parsed.HTML)
	}
}
