package imapmail

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"outlookgo/internal/mailhtml"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-message"
	_ "github.com/emersion/go-message/charset" // registers the decoders for mail that is not UTF-8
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
	ContentID   string // shown inside the message where the HTML part refers to cid:<id>
}

// ParsedMessage is a fully parsed message.
type ParsedMessage struct {
	Subject     string
	From        string
	To          string
	Cc          string
	ReplyTo     string
	Date        time.Time
	Text        string
	HTML        string
	MessageID   string
	References  []string
	Read        bool // set by Client.Read
	Attachments []AttachmentInfo
}

// Read fetches and parses a full message by UID.
func (c *Client) Read(folder string, uid uint32) (*ParsedMessage, error) {
	raw, flags, err := c.rawMessage(folder, uid)
	if err != nil {
		return nil, err
	}
	msg, err := ParseMessage(raw)
	if err != nil {
		return nil, err
	}
	msg.Read = slices.Contains(flags, imap.FlagSeen)
	return msg, nil
}

func (c *Client) rawMessage(folder string, uid uint32) ([]byte, []imap.Flag, error) {
	if folder == "" {
		folder = "INBOX"
	}
	if _, err := c.c.Select(folder, nil).Wait(); err != nil {
		return nil, nil, err
	}
	section := &imap.FetchItemBodySection{Peek: true}
	opts := &imap.FetchOptions{
		UID:         true,
		Flags:       true,
		BodySection: []*imap.FetchItemBodySection{section},
	}
	msgs, err := c.c.Fetch(imap.UIDSetNum(imap.UID(uid)), opts).Collect()
	if err != nil {
		return nil, nil, err
	}
	if len(msgs) == 0 {
		return nil, nil, fmt.Errorf("message UID %d not found in %s", uid, folder)
	}
	raw := msgs[0].FindBodySection(section)
	if raw == nil {
		return nil, nil, fmt.Errorf("message UID %d has no body", uid)
	}
	return raw, msgs[0].Flags, nil
}

// ParseMessage parses a raw RFC 5322 message into text/html/attachments.
func ParseMessage(raw []byte) (*ParsedMessage, error) {
	mr, err := gomail.CreateReader(bytes.NewReader(raw))
	if err != nil && !message.IsUnknownCharset(err) {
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
	out.References, _ = mr.Header.MsgIDList("References")
	out.From = headerAddresses(&mr.Header, "From")
	out.ReplyTo = headerAddresses(&mr.Header, "Reply-To")
	out.To = headerAddresses(&mr.Header, "To")
	out.Cc = headerAddresses(&mr.Header, "Cc")

	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil && !message.IsUnknownCharset(err) {
			break
		}
		switch h := part.Header.(type) {
		case *gomail.InlineHeader:
			ct, _, _ := h.ContentType()
			data, _ := io.ReadAll(io.LimitReader(part.Body, 25<<20))
			name := inlineName(h, ct)
			isText := ct == "" || strings.HasPrefix(ct, "text/")
			switch started := out.Text != "" || out.HTML != ""; {
			case isText && (name == "" || !started && ct != "text/calendar"):
				if ct == "text/html" {
					out.HTML += string(data)
				} else {
					out.Text += string(data)
				}
			default: // a picture inside the message, or a file its sender wants to show
				out.Attachments = append(out.Attachments, AttachmentInfo{
					Filename: name, ContentType: ct, Data: data, ContentID: contentID(h),
				})
			}
		case *gomail.AttachmentHeader:
			name, _ := h.Filename()
			ct, _, _ := h.ContentType()
			data, _ := io.ReadAll(io.LimitReader(part.Body, 50<<20))
			out.Attachments = append(out.Attachments, AttachmentInfo{
				Filename: name, ContentType: ct, Data: data, ContentID: contentID(h),
			})
		}
	}
	return out, nil
}

// inlineName is the file name of a part that is not marked as an attachment.
func inlineName(h *gomail.InlineHeader, contentType string) string {
	file := gomail.AttachmentHeader{Header: h.Header}
	if name, _ := file.Filename(); name != "" {
		return name
	}
	if contentType == "text/calendar" {
		return "invite.ics"
	}
	return ""
}

func contentID(h gomail.PartHeader) string {
	return strings.Trim(strings.TrimSpace(h.Get("Content-Id")), "<>")
}

// maxInlineImages limits how much picture data HTMLWithImages embeds.
const maxInlineImages = 8 << 20

// HTMLWithImages returns the HTML part with the pictures that came with the
// message embedded, so it can be displayed on its own, and the positions of the
// attachments that are visible in it.
func (m *ParsedMessage) HTMLWithImages() (string, map[int]bool) {
	budget := maxInlineImages
	wanted := mailhtml.PictureIDs(m.HTML)
	addresses, shown := map[string]string{}, map[int]bool{}
	for i, a := range m.Attachments {
		id := mailhtml.PictureID(a.ContentID)
		pictureType, ok := mailhtml.PictureType(a.ContentType)
		if !ok || !wanted[id] || len(a.Data) > budget {
			continue
		}
		delete(wanted, id)
		budget -= len(a.Data)
		addresses[id] = "data:" + pictureType + ";base64," + base64.StdEncoding.EncodeToString(a.Data)
		shown[i] = true
	}
	return mailhtml.ReplacePictures(m.HTML, addresses), shown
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
