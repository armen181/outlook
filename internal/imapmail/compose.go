package imapmail

import (
	"fmt"
	"strings"
	"time"
)

// BuildReply loads a message and builds a reply (or reply-all) message.
func (c *Client) BuildReply(folder string, uid uint32, self string, all bool, intro string) (*Outgoing, error) {
	if folder == "" {
		folder = "INBOX"
	}
	orig, err := c.Read(folder, uid)
	if err != nil {
		return nil, err
	}
	to := addressesFromHeader(orig.From)
	if all {
		to = append(to, addressesFromHeader(orig.To)...)
		to = append(to, addressesFromHeader(orig.Cc)...)
	}
	to = dedupeAddresses(dropAddress(to, self))
	if len(to) == 0 {
		return nil, fmt.Errorf("message has no reply address")
	}
	body := strings.TrimRight(intro, "\n")
	if orig.Text != "" {
		quoted := "> " + strings.ReplaceAll(strings.TrimRight(orig.Text, "\n"), "\n", "\n> ")
		header := fmt.Sprintf("On %s, %s wrote:", orig.Date.Format("Mon, 02 Jan 2006 15:04"), orig.From)
		if body != "" {
			body += "\n\n" + header + "\n" + quoted
		} else {
			body = header + "\n" + quoted
		}
	}
	return &Outgoing{
		From:       self,
		To:         to,
		Subject:    ensurePrefix(orig.Subject, "Re: "),
		TextBody:   body,
		InReplyTo:  orig.MessageID,
		References: []string{orig.MessageID},
	}, nil
}

// BuildForward loads a message and builds a forwarded message including the
// original body and attachments.
func (c *Client) BuildForward(folder string, uid uint32, self string, to []string, intro string) (*Outgoing, error) {
	if folder == "" {
		folder = "INBOX"
	}
	orig, err := c.Read(folder, uid)
	if err != nil {
		return nil, err
	}
	quoted := intro
	if quoted != "" {
		quoted += "\n\n"
	}
	quoted += fmt.Sprintf("---------- Forwarded message ----------\nFrom: %s\nDate: %s\nSubject: %s\n\n%s",
		orig.From, orig.Date.Format(time.RFC3339), orig.Subject, orig.Text)
	out := &Outgoing{
		From:     self,
		To:       to,
		Subject:  ensurePrefix(orig.Subject, "Fwd: "),
		TextBody: quoted,
	}
	for _, a := range orig.Attachments {
		out.Attachments = append(out.Attachments, OutgoingAttachment{
			Filename: a.Filename, ContentType: a.ContentType, Data: a.Data,
		})
	}
	return out, nil
}

func addressesFromHeader(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if i := strings.LastIndex(part, "<"); i >= 0 && strings.HasSuffix(part, ">") {
			part = part[i+1 : len(part)-1]
		}
		part = strings.TrimSpace(part)
		if strings.Contains(part, "@") {
			out = append(out, part)
		}
	}
	return out
}

func dropAddress(addrs []string, self string) []string {
	var out []string
	for _, a := range addrs {
		if !strings.EqualFold(a, self) {
			out = append(out, a)
		}
	}
	return out
}

func dedupeAddresses(addrs []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, a := range addrs {
		key := strings.ToLower(a)
		if !seen[key] {
			seen[key] = true
			out = append(out, a)
		}
	}
	return out
}

func ensurePrefix(s, prefix string) string {
	if strings.HasPrefix(strings.ToLower(s), strings.ToLower(prefix)) {
		return s
	}
	return prefix + s
}
