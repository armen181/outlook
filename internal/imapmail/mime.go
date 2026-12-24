package imapmail

import (
	"bytes"
	"fmt"
	"outlookgo/internal/mailhtml"
	"strings"
	"time"

	"github.com/emersion/go-message"
	gomail "github.com/emersion/go-message/mail"
)

// Outgoing is an outgoing message.
type Outgoing struct {
	From        string
	To          []string
	Cc          []string
	Bcc         []string
	Subject     string
	TextBody    string
	HTMLBody    string
	InReplyTo   string
	References  []string
	Attachments []OutgoingAttachment
}

// OutgoingAttachment is a file attachment.
type OutgoingAttachment struct {
	Filename    string
	ContentType string
	Data        []byte
	ContentID   string // shown inside the message where the HTML body refers to cid:<id>
}

// BuildMIME renders the outgoing message as an RFC 5322 MIME document. Blind
// copies are validated but not mentioned: everyone receives this document.
func BuildMIME(msg Outgoing) ([]byte, error) {
	var buf bytes.Buffer
	hdr := gomail.Header{}
	hdr.SetDate(time.Now())
	hdr.SetSubject(msg.Subject)
	if err := hdr.GenerateMessageID(); err != nil {
		return nil, err
	}
	from, err := gomail.ParseAddress(msg.From)
	if err != nil {
		return nil, fmt.Errorf("invalid from address %q: %w", msg.From, err)
	}
	hdr.SetAddressList("From", []*gomail.Address{from})
	if list, err := parseAddressList(msg.To); err == nil {
		hdr.SetAddressList("To", list)
	} else {
		return nil, fmt.Errorf("invalid To: %w", err)
	}
	if len(msg.Cc) > 0 {
		list, err := parseAddressList(msg.Cc)
		if err != nil {
			return nil, fmt.Errorf("invalid Cc: %w", err)
		}
		hdr.SetAddressList("Cc", list)
	}
	if _, err := parseAddressList(msg.Bcc); err != nil {
		return nil, fmt.Errorf("invalid Bcc: %w", err)
	}
	hdr.SetMsgIDList("In-Reply-To", bareIDs(msg.InReplyTo))
	hdr.SetMsgIDList("References", bareIDs(msg.References...))

	hdr.SetContentType("multipart/mixed", nil)
	w, err := message.CreateWriter(&buf, hdr.Header)
	if err != nil {
		return nil, err
	}
	pictures, files := msg.split()
	if err := writeBody(w, msg, pictures); err != nil {
		return nil, err
	}
	for _, att := range files {
		if err := writeFile(w, att, "attachment"); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// split separates the pictures the HTML body shows from the other attachments.
func (msg *Outgoing) split() (pictures, files []OutgoingAttachment) {
	wanted := mailhtml.PictureIDs(msg.HTMLBody)
	for _, att := range msg.Attachments {
		if att.ContentID != "" && wanted[mailhtml.PictureID(att.ContentID)] {
			pictures = append(pictures, att)
		} else {
			files = append(files, att)
		}
	}
	return pictures, files
}

// writeBody writes the text and HTML versions, together with the pictures the
// HTML shows.
func writeBody(w *message.Writer, msg Outgoing, pictures []OutgoingAttachment) error {
	if len(pictures) > 0 {
		related, err := createMultipart(w, "multipart/related")
		if err != nil {
			return err
		}
		if err := writeBody(related, msg, nil); err != nil {
			return err
		}
		for _, att := range pictures {
			if err := writeFile(related, att, "inline"); err != nil {
				return err
			}
		}
		return related.Close()
	}
	alternative, err := createMultipart(w, "multipart/alternative")
	if err != nil {
		return err
	}
	text := msg.TextBody
	if text == "" {
		text = mailhtml.Text(msg.HTMLBody)
	}
	if err := writeText(alternative, "text/plain", text); err != nil {
		return err
	}
	if msg.HTMLBody != "" {
		if err := writeText(alternative, "text/html", msg.HTMLBody); err != nil {
			return err
		}
	}
	return alternative.Close()
}

func createMultipart(w *message.Writer, contentType string) (*message.Writer, error) {
	h := message.Header{}
	h.SetContentType(contentType, nil)
	return w.CreatePart(h)
}

func writeText(w *message.Writer, contentType, text string) error {
	h := message.Header{}
	h.SetContentType(contentType, map[string]string{"charset": "utf-8"})
	h.Set("Content-Transfer-Encoding", "quoted-printable")
	return writePart(w, h, []byte(text))
}

func writeFile(w *message.Writer, att OutgoingAttachment, disposition string) error {
	ct := att.ContentType
	if ct == "" {
		ct = "application/octet-stream"
	}
	h := message.Header{}
	h.SetContentType(ct, nil)
	h.SetContentDisposition(disposition, map[string]string{"filename": att.Filename})
	h.Set("Content-Transfer-Encoding", "base64")
	if att.ContentID != "" {
		h.Set("Content-Id", "<"+att.ContentID+">")
	}
	return writePart(w, h, att.Data)
}

func writePart(w *message.Writer, h message.Header, data []byte) error {
	part, err := w.CreatePart(h)
	if err != nil {
		return err
	}
	if _, err := part.Write(data); err != nil {
		return err
	}
	return part.Close()
}

func bareIDs(ids ...string) []string {
	var out []string
	for _, id := range ids {
		if id = strings.Trim(id, "<> "); id != "" {
			out = append(out, id)
		}
	}
	return out
}

func parseAddressList(addrs []string) ([]*gomail.Address, error) {
	out := make([]*gomail.Address, 0, len(addrs))
	for _, a := range addrs {
		parsed, err := gomail.ParseAddress(strings.TrimSpace(a))
		if err != nil {
			return nil, fmt.Errorf("%q is not an email address", a)
		}
		out = append(out, parsed)
	}
	return out, nil
}
