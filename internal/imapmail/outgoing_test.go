package imapmail

import (
	"strings"
	"testing"
	"time"
)

func htmlOriginal() *ParsedMessage {
	return &ParsedMessage{
		From: "Bob <bob@x.com>", To: "alice@x.com", Subject: "Offer", Date: time.Date(2026, 2, 3, 4, 5, 0, 0, time.UTC),
		HTML: `<html><head><style>p{color:red}</style></head><body><p>First&nbsp;line</p><p>Fish &amp; chips<img src="cid:logo"></p></body></html>`,
		Attachments: []AttachmentInfo{
			{Filename: "logo.png", ContentType: "image/png", Data: []byte("png"), ContentID: "logo"},
			{Filename: "terms.pdf", ContentType: "application/pdf", Data: []byte("pdf")},
		},
	}
}

func TestPlainPartOfAnAnswerIsReadable(t *testing.T) {
	d := Draft{To: []string{"bob@x.com"}, HTML: "<div>Hi Bob,</div><div>Terms &amp; price are fine.</div>"}
	reply, err := htmlOriginal().Reply("alice@x.com", false, d)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(reply.TextBody, "Hi Bob,\nTerms & price are fine.\n\n") || !strings.HasSuffix(reply.TextBody, "\n> First line\n> Fish & chips") {
		t.Errorf("reply text = %q", reply.TextBody)
	}
	forward, err := htmlOriginal().Forward("alice@x.com", d)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(forward.TextBody, "\n\nFirst line\nFish & chips") {
		t.Errorf("forward text = %q", forward.TextBody)
	}
}

func TestReplyBringsTheQuotedPictures(t *testing.T) {
	reply, err := htmlOriginal().Reply("alice@x.com", false, Draft{HTML: "<p>ok</p>"})
	if err != nil {
		t.Fatal(err)
	}
	if len(reply.Attachments) != 1 || reply.Attachments[0].ContentID != "logo" {
		t.Errorf("attachments = %+v, want only the quoted picture", reply.Attachments)
	}
	if plain, err := htmlOriginal().Reply("alice@x.com", false, Draft{Text: "ok"}); err != nil || len(plain.Attachments) != 0 {
		t.Errorf("plain reply: %d attachments, %v", len(plain.Attachments), err)
	}
}

func TestPicturesInTheTextKeepTheirPlaceAndName(t *testing.T) {
	raw, err := BuildMIME(Outgoing{
		From: "alice@x.com", Bcc: []string{"bob@x.com"}, Subject: "s", HTMLBody: `<p>see <img src="cid:shot"></p>`,
		Attachments: []OutgoingAttachment{
			{Filename: "shot.png", ContentType: "image/png", Data: []byte("png"), ContentID: "shot"},
			{Filename: "Prüfung.pdf", ContentType: "application/pdf", Data: []byte("pdf")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if head, _, _ := strings.Cut(string(raw), "\r\n\r\n"); strings.Contains(head, "\nTo:") {
		t.Errorf("an empty To line was written:\n%s", head)
	}
	if !strings.Contains(string(raw), "multipart/related") || !strings.Contains(string(raw), "Content-Disposition: inline; filename=shot.png") {
		t.Error("the picture is not related to the text")
	}
	msg, err := ParseMessage(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(msg.Attachments) != 2 {
		t.Fatalf("attachments = %+v", msg.Attachments)
	}
	if a := msg.Attachments[0]; a.Filename != "shot.png" || a.ContentID != "shot" || string(a.Data) != "png" {
		t.Errorf("picture = %+v", a)
	}
	if a := msg.Attachments[1]; a.Filename != "Prüfung.pdf" || a.ContentID != "" || string(a.Data) != "pdf" {
		t.Errorf("file = %+v", a)
	}
	if msg.Text != "see" || !strings.Contains(msg.HTML, "cid:shot") {
		t.Errorf("text = %q, html = %q", msg.Text, msg.HTML)
	}
}

func TestCopyOnlyAnswers(t *testing.T) {
	bcc := []string{"eve@x.com"}
	if _, err := htmlOriginal().Forward("alice@x.com", Draft{To: []string{}, Bcc: bcc}); err != nil {
		t.Errorf("forward to Bcc only: %v", err)
	}
	if _, err := htmlOriginal().Reply("alice@x.com", false, Draft{To: []string{}, Bcc: bcc}); err != nil {
		t.Errorf("reply to Bcc only: %v", err)
	}
	if _, err := htmlOriginal().Reply("alice@x.com", false, Draft{To: []string{}, Cc: []string{}}); err == nil {
		t.Error("a reply to nobody must be refused")
	}
}

// Files that are sent inline are still files, not part of the text.
func TestInlineFilesAreAttachments(t *testing.T) {
	msg, err := ParseMessage(crlf(`From: a@x.com
Content-Type: multipart/mixed; boundary=B

--B
Content-Type: text/plain

Hello
--B
Content-Type: text/plain
Content-Disposition: inline; filename=log.txt

line 1
--B
Content-Type: text/calendar; method=REQUEST

BEGIN:VCALENDAR
--B--
`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(msg.Text) != "Hello" || len(msg.Attachments) != 2 {
		t.Fatalf("text = %q, attachments = %+v", msg.Text, msg.Attachments)
	}
	if a, b := msg.Attachments[0].Filename, msg.Attachments[1].Filename; a != "log.txt" || b != "invite.ics" {
		t.Errorf("names = %q, %q", a, b)
	}
}
