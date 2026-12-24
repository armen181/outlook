package imapmail

import (
	"fmt"
	"html"
	"outlookgo/internal/mailhtml"
	"regexp"
	"strings"
)

// Draft is what the user entered for a reply or forward. Nil recipient lists
// and an empty subject keep the suggested ones; an empty non-nil list removes
// them.
type Draft struct {
	To, Cc, Bcc []string
	Subject     string
	Text        string
	HTML        string
	Attachments []OutgoingAttachment
}

// BuildReply loads a message and builds a reply (or reply-all) message.
func (c *Client) BuildReply(folder string, uid uint32, self string, all bool, intro string) (*Outgoing, error) {
	orig, err := c.Read(folder, uid)
	if err != nil {
		return nil, err
	}
	return orig.Reply(self, all, Draft{Text: intro})
}

// BuildForward loads a message and builds a forwarded message including the
// original body and attachments.
func (c *Client) BuildForward(folder string, uid uint32, self string, to []string, intro string) (*Outgoing, error) {
	orig, err := c.Read(folder, uid)
	if err != nil {
		return nil, err
	}
	return orig.Forward(self, Draft{To: to, Text: intro})
}

// Reply answers the message, quoting it below the user's text.
func (m *ParsedMessage) Reply(self string, all bool, d Draft) (*Outgoing, error) {
	from := m.ReplyTo
	if from == "" {
		from = m.From
	}
	to, cc := dropAddress(addressesFromHeader(from), self), []string{}
	if all || len(to) == 0 { // without all: replying to one's own message
		to = append(to, dropAddress(addressesFromHeader(m.To), self)...)
	}
	if all {
		cc = dropAddress(addressesFromHeader(m.Cc), self)
	}
	out := m.outgoing(self, "Re: ", d)
	out.To, out.Cc = dedupeAddresses(to), dedupeAddresses(cc)
	if d.To != nil {
		out.To = d.To
	}
	if d.Cc != nil {
		out.Cc = d.Cc
	}
	if len(out.To) == 0 && (d.To == nil || len(out.Cc)+len(out.Bcc) == 0) {
		return nil, fmt.Errorf("message has no reply address")
	}
	out.InReplyTo = m.MessageID
	out.References = append(append([]string{}, m.References...), m.MessageID)

	intro := fmt.Sprintf("On %s, %s wrote:", m.Date.Format("Mon, 02 Jan 2006 15:04"), m.From)
	quoted := "> " + strings.ReplaceAll(strings.TrimRight(m.PlainText(), "\n"), "\n", "\n> ")
	out.TextBody = joinText(d.Text, intro+"\n"+quoted)
	if d.HTML != "" {
		out.TextBody = joinText(mailhtml.Text(d.HTML), intro+"\n"+quoted)
		out.HTMLBody = d.HTML + "<br><div>" + html.EscapeString(intro) + "</div>" +
			`<blockquote style="margin:0 0 0 .8ex;border-left:2px solid #ccc;padding-left:1ex">` + m.htmlFragment() + "</blockquote>"
		out.Attachments = append(out.Attachments, m.quotedPictures()...)
	}
	return out, nil
}

// Forward passes the message on, including its attachments.
func (m *ParsedMessage) Forward(self string, d Draft) (*Outgoing, error) {
	if len(d.To)+len(d.Cc)+len(d.Bcc) == 0 {
		return nil, fmt.Errorf("at least one recipient is required")
	}
	out := m.outgoing(self, "Fwd: ", d)
	out.To, out.Cc = d.To, d.Cc

	lines := []string{
		"---------- Forwarded message ----------", "From: " + m.From,
		"Date: " + m.Date.Format("Mon, 02 Jan 2006 15:04"), "Subject: " + m.Subject, "To: " + m.To,
	}
	quoted := strings.Join(lines, "\n") + "\n\n" + m.PlainText()
	out.TextBody = joinText(d.Text, quoted)
	if d.HTML != "" {
		out.TextBody = joinText(mailhtml.Text(d.HTML), quoted)
		for i := range lines {
			lines[i] = html.EscapeString(lines[i])
		}
		out.HTMLBody = d.HTML + "<br><div>" + strings.Join(lines, "<br>") + "</div><br>" + m.htmlFragment()
	}
	for _, a := range m.Attachments {
		out.Attachments = append(out.Attachments, OutgoingAttachment(a))
	}
	return out, nil
}

func (m *ParsedMessage) outgoing(self, prefix string, d Draft) *Outgoing {
	subject := d.Subject
	if subject == "" {
		subject = ensurePrefix(m.Subject, prefix)
	}
	return &Outgoing{From: self, Bcc: d.Bcc, Subject: subject, Attachments: append([]OutgoingAttachment(nil), d.Attachments...)}
}

// PlainText is the readable text of the message, derived from the HTML part
// when the sender provided no other.
func (m *ParsedMessage) PlainText() string {
	if strings.TrimSpace(m.Text) == "" && m.HTML != "" {
		return mailhtml.Text(m.HTML)
	}
	return m.Text
}

// quotedPictures are the pictures the HTML of the message refers to.
func (m *ParsedMessage) quotedPictures() []OutgoingAttachment {
	var out []OutgoingAttachment
	wanted := mailhtml.PictureIDs(m.HTML)
	for _, a := range m.Attachments {
		if a.ContentID != "" && wanted[mailhtml.PictureID(a.ContentID)] {
			out = append(out, OutgoingAttachment(a))
		}
	}
	return out
}

var (
	bodyOpen  = regexp.MustCompile(`(?i)<body[^>]*>`)
	bodyClose = regexp.MustCompile(`(?i)</body\s*>`)
)

// htmlFragment is the message body without the surrounding document, so it can
// be embedded in another one.
func (m *ParsedMessage) htmlFragment() string {
	if m.HTML == "" {
		return strings.ReplaceAll(html.EscapeString(m.Text), "\n", "<br>")
	}
	s := m.HTML
	if at := bodyOpen.FindStringIndex(s); at != nil {
		s = s[at[1]:]
	}
	if at := bodyClose.FindStringIndex(s); at != nil {
		s = s[:at[0]]
	}
	return s
}

func joinText(own, quoted string) string {
	if own = strings.TrimRight(own, "\n"); own == "" {
		return quoted
	}
	return own + "\n\n" + quoted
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
