package imapmail

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"time"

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
}

// BuildMIME renders the outgoing message as an RFC 5322 MIME document.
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
	if len(msg.Bcc) > 0 {
		list, err := parseAddressList(msg.Bcc)
		if err != nil {
			return nil, fmt.Errorf("invalid Bcc: %w", err)
		}
		hdr.SetAddressList("Bcc", list)
	}
	if msg.InReplyTo != "" {
		hdr.Set("In-Reply-To", "<"+strings.Trim(msg.InReplyTo, "<>")+">")
	}
	if len(msg.References) > 0 {
		refs := make([]string, 0, len(msg.References))
		for _, r := range msg.References {
			if r != "" {
				refs = append(refs, "<"+strings.Trim(r, "<>")+">")
			}
		}
		hdr.SetMsgIDList("References", refs)
	}

	w, err := gomail.CreateWriter(&buf, hdr)
	if err != nil {
		return nil, err
	}
	iw, err := w.CreateInline()
	if err != nil {
		return nil, err
	}
	text := msg.TextBody
	if text == "" && msg.HTMLBody != "" {
		text = stripHTML(msg.HTMLBody)
	}
	if text != "" {
		th := gomail.InlineHeader{}
		th.SetContentType("text/plain", map[string]string{"charset": "utf-8"})
		pw, err := iw.CreatePart(th)
		if err != nil {
			return nil, err
		}
		if _, err := io.WriteString(pw, text); err != nil {
			return nil, err
		}
		if err := pw.Close(); err != nil {
			return nil, err
		}
	}
	if msg.HTMLBody != "" {
		hh := gomail.InlineHeader{}
		hh.SetContentType("text/html", map[string]string{"charset": "utf-8"})
		pw, err := iw.CreatePart(hh)
		if err != nil {
			return nil, err
		}
		if _, err := io.WriteString(pw, msg.HTMLBody); err != nil {
			return nil, err
		}
		if err := pw.Close(); err != nil {
			return nil, err
		}
	}
	if err := iw.Close(); err != nil {
		return nil, err
	}
	for _, att := range msg.Attachments {
		ah := gomail.AttachmentHeader{}
		ct := att.ContentType
		if ct == "" {
			ct = "application/octet-stream"
		}
		ah.SetContentType(ct, nil)
		ah.SetFilename(att.Filename)
		aw, err := w.CreateAttachment(ah)
		if err != nil {
			return nil, err
		}
		if _, err := aw.Write(att.Data); err != nil {
			return nil, err
		}
		if err := aw.Close(); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func parseAddressList(addrs []string) ([]*gomail.Address, error) {
	out := make([]*gomail.Address, 0, len(addrs))
	for _, a := range addrs {
		parsed, err := gomail.ParseAddress(strings.TrimSpace(a))
		if err != nil {
			return nil, err
		}
		out = append(out, parsed)
	}
	return out, nil
}

func stripHTML(s string) string {
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
		case !inTag:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}
