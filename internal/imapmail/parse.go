package imapmail

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	gomail "github.com/emersion/go-message/mail"
)

func formatAddresses(addrs []imap.Address) string {
	parts := make([]string, 0, len(addrs))
	for _, a := range addrs {
		if a.Name != "" {
			parts = append(parts, fmt.Sprintf("%s <%s@%s>", a.Name, a.Mailbox, a.Host))
		} else {
			parts = append(parts, fmt.Sprintf("%s@%s", a.Mailbox, a.Host))
		}
	}
	return strings.Join(parts, ", ")
}

// AttachmentInfo is a parsed attachment.
type AttachmentInfo struct {
	Filename    string
	ContentType string
	Data        []byte
}

// ParsedMessage is a fully parsed message.
type ParsedMessage struct {
	Subject     string
	From        string
	To          string
	Cc          string
	Date        time.Time
	Text        string
	HTML        string
	MessageID   string
	Attachments []AttachmentInfo
}

// Read fetches and parses a full message by UID.
func (c *Client) Read(folder string, uid uint32) (*ParsedMessage, error) {
	raw, err := c.rawMessage(folder, uid)
	if err != nil {
		return nil, err
	}
	return ParseMessage(raw)
}

func (c *Client) rawMessage(folder string, uid uint32) ([]byte, error) {
	if folder == "" {
		folder = "INBOX"
	}
	if _, err := c.c.Select(folder, nil).Wait(); err != nil {
		return nil, err
	}
	section := &imap.FetchItemBodySection{Peek: true}
	opts := &imap.FetchOptions{
		UID:         true,
		BodySection: []*imap.FetchItemBodySection{section},
	}
	msgs, err := c.c.Fetch(imap.UIDSetNum(imap.UID(uid)), opts).Collect()
	if err != nil {
		return nil, err
	}
	if len(msgs) == 0 {
		return nil, fmt.Errorf("message UID %d not found in %s", uid, folder)
	}
	raw := msgs[0].FindBodySection(section)
	if raw == nil {
		return nil, fmt.Errorf("message UID %d has no body", uid)
	}
	return raw, nil
}

// ParseMessage parses a raw RFC 5322 message into text/html/attachments.
func ParseMessage(raw []byte) (*ParsedMessage, error) {
	mr, err := gomail.CreateReader(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("parse message: %w", err)
	}
	defer mr.Close()

	out := &ParsedMessage{}
	if subj, err := mr.Header.Subject(); err == nil {
		out.Subject = subj
	}
	if d, err := mr.Header.Date(); err == nil {
		out.Date = d
	}
	if id, err := mr.Header.MessageID(); err == nil {
		out.MessageID = id
	}
	out.From = headerAddresses(&mr.Header, "From")
	out.To = headerAddresses(&mr.Header, "To")
	out.Cc = headerAddresses(&mr.Header, "Cc")

	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			break
		}
		switch h := part.Header.(type) {
		case *gomail.InlineHeader:
			ct, _, _ := h.ContentType()
			data, _ := io.ReadAll(io.LimitReader(part.Body, 25<<20))
			switch ct {
			case "text/html":
				out.HTML += string(data)
			default:
				out.Text += string(data)
			}
		case *gomail.AttachmentHeader:
			name, _ := h.Filename()
			ct, _, _ := h.ContentType()
			data, _ := io.ReadAll(io.LimitReader(part.Body, 50<<20))
			out.Attachments = append(out.Attachments, AttachmentInfo{Filename: name, ContentType: ct, Data: data})
		}
	}
	return out, nil
}

func headerAddresses(h *gomail.Header, key string) string {
	addrs, err := h.AddressList(key)
	if err != nil {
		return ""
	}
	parts := make([]string, 0, len(addrs))
	for _, a := range addrs {
		if a.Name != "" {
			parts = append(parts, fmt.Sprintf("%s <%s>", a.Name, a.Address))
		} else {
			parts = append(parts, a.Address)
		}
	}
	return strings.Join(parts, ", ")
}

// SaveAttachments writes the given attachments into dir.
func SaveAttachments(atts []AttachmentInfo, dir string) ([]string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	var saved []string
	for i, att := range atts {
		name := filepath.Base(att.Filename)
		if name == "" || name == "." || name == "/" {
			name = fmt.Sprintf("attachment-%d", i+1)
		}
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, att.Data, 0o644); err != nil {
			return saved, err
		}
		saved = append(saved, path)
	}
	return saved, nil
}
