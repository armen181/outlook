package imapmail

import (
	"encoding/base64"
	"strings"
	"testing"
)

func crlf(s string) []byte { return []byte(strings.ReplaceAll(s, "\n", "\r\n")) }

func TestParseMessageCharsets(t *testing.T) {
	for _, tc := range []struct{ name, charset, raw, want string }{
		{"latin-1", "iso-8859-1", "Gr\xfc\xdfe", "Grüße"},
		{"windows-1251", "windows-1251", "\xcf\xf0\xe8\xe2\xe5\xf2", "Привет"},
		{"koi8-r", "koi8-r", "\xf0\xd2\xc9\xd7\xc5\xd4", "Привет"},
		{"gb2312", "gb2312", "\xc4\xe3\xba\xc3", "你好"},
		{"utf-8", "utf-8", "Բարեւ", "Բարեւ"},
	} {
		body := base64.StdEncoding.EncodeToString([]byte(tc.raw))
		msg, err := ParseMessage(crlf("From: a@b.c\nSubject: =?" + tc.charset + "?B?" + body + "?=\nMIME-Version: 1.0\n" +
			"Content-Type: text/plain; charset=" + tc.charset + "\nContent-Transfer-Encoding: base64\n\n" + body + "\n"))
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if msg.Text != tc.want || msg.Subject != tc.want {
			t.Errorf("%s: subject %q, text %q, want %q", tc.name, msg.Subject, msg.Text, tc.want)
		}
	}
}

func TestParseMessageUnknownCharsetKeepsOtherParts(t *testing.T) {
	msg, err := ParseMessage(crlf("From: a@b.c\nMIME-Version: 1.0\nContent-Type: multipart/mixed; boundary=B\n\n" +
		"--B\nContent-Type: text/plain; charset=x-made-up\n\nplain ascii\n" +
		"--B\nContent-Type: application/pdf\nContent-Disposition: attachment; filename=plan.pdf\n\nPDF\n--B--\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(msg.Text, "plain ascii") || len(msg.Attachments) != 1 {
		t.Errorf("text %q, attachments %d", msg.Text, len(msg.Attachments))
	}
}

const inlineImageMessage = "From: Bob <bob@example.com>\nReply-To: Desk <desk@example.com>\nTo: alice@example.com, Carol <carol@example.com>\nCc: dan@example.com\n" +
	"Subject: Pic\nMessage-ID: <m2@example.com>\nReferences: <m0@example.com> <m1@example.com>\nMIME-Version: 1.0\nContent-Type: multipart/related; boundary=B\n\n" +
	"--B\nContent-Type: text/html; charset=utf-8\n\n<html><body class=\"x\"><p>See <img src=\"cid:logo@x\"></p></body></html>\n" +
	"--B\nContent-Type: image/png\nContent-Disposition: inline; filename=logo.png\nContent-ID: <logo@x>\nContent-Transfer-Encoding: base64\n\niVBORw0KGgo=\n--B--\n"

func TestInlineImageIsNotText(t *testing.T) {
	msg, err := ParseMessage(crlf(inlineImageMessage))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(msg.Text, "PNG") {
		t.Errorf("image bytes ended up in the text: %q", msg.Text)
	}
	if len(msg.Attachments) != 1 {
		t.Fatalf("attachments = %+v", msg.Attachments)
	}
	if a := msg.Attachments[0]; a.ContentID != "logo@x" || a.Filename != "logo.png" || a.ContentType != "image/png" {
		t.Errorf("attachment = %+v", a)
	}
	if html, shown := msg.HTMLWithImages(); !strings.Contains(html, `src="data:image/png;base64,iVBORw0KGgo="`) || !shown[0] {
		t.Errorf("html = %s", html)
	}
	if msg.ReplyTo != "Desk <desk@example.com>" || len(msg.References) != 2 {
		t.Errorf("reply-to %q, references %v", msg.ReplyTo, msg.References)
	}
}

func TestComposeResponse(t *testing.T) {
	orig, err := ParseMessage(crlf(inlineImageMessage))
	if err != nil {
		t.Fatal(err)
	}
	const self = "Alice@Example.com"

	reply, err := orig.Reply(self, false, Draft{Text: "Hello"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(reply.To, ",") != "desk@example.com" || len(reply.Cc) != 0 {
		t.Errorf("reply goes to %v / %v, want the Reply-To address", reply.To, reply.Cc)
	}
	if !strings.HasPrefix(reply.TextBody, "Hello\n") || !strings.Contains(reply.TextBody, "> See") {
		t.Errorf("an HTML-only original is not quoted: %q", reply.TextBody)
	}
	raw, err := BuildMIME(*reply)
	if err != nil {
		t.Fatal(err)
	}
	head := strings.ReplaceAll(string(raw), "\r\n ", " ")
	if !strings.Contains(head, "References: <m0@example.com> <m1@example.com> <m2@example.com>") || !strings.Contains(head, "In-Reply-To: <m2@example.com>") {
		t.Errorf("thread headers:\n%s", head[:strings.Index(head, "\r\n\r\n")])
	}

	all, err := orig.Reply(self, true, Draft{Text: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(all.To, ",") != "desk@example.com,carol@example.com" || strings.Join(all.Cc, ",") != "dan@example.com" {
		t.Errorf("reply-all goes to %v / %v", all.To, all.Cc)
	}

	edited, err := orig.Reply(self, true, Draft{
		To: []string{"Eve <eve@example.com>"}, Cc: []string{}, Bcc: []string{"b@example.com"}, Subject: "New subject",
		HTML: "<b>Rich</b>", Attachments: []OutgoingAttachment{{Filename: "a.txt", Data: []byte("x")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if edited.To[0] != "Eve <eve@example.com>" || len(edited.Cc) != 0 || len(edited.Bcc) != 1 || edited.Subject != "New subject" || len(edited.Attachments) != 2 {
		t.Errorf("edited reply = %+v", edited)
	}
	if !strings.HasPrefix(edited.HTMLBody, "<b>Rich</b>") || !strings.Contains(edited.HTMLBody, "<blockquote") || strings.Contains(edited.HTMLBody, "<body") {
		t.Errorf("html reply = %s", edited.HTMLBody)
	}

	fwd, err := orig.Forward(self, Draft{To: []string{"f@example.com"}, HTML: "<p>fyi</p>", Attachments: []OutgoingAttachment{{Filename: "b.txt"}}})
	if err != nil {
		t.Fatal(err)
	}
	if fwd.Subject != "Fwd: Pic" || len(fwd.Attachments) != 2 || !strings.Contains(fwd.HTMLBody, "cid:logo@x") {
		t.Errorf("forward = %+v", fwd)
	}
	raw, err = BuildMIME(*fwd)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParseMessage(raw)
	if err != nil {
		t.Fatal(err)
	}
	if html, _ := got.HTMLWithImages(); !strings.Contains(html, "data:image/png") {
		t.Error("the forwarded picture is lost")
	}
	if _, err := orig.Forward(self, Draft{}); err == nil {
		t.Error("a forward without recipients must be refused")
	}
}
