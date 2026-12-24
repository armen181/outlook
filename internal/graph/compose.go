package graph

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Response kinds for SendResponse.
const (
	ResponseReply    = "reply"
	ResponseReplyAll = "replyAll"
	ResponseForward  = "forward"
)

var createActions = map[string]string{
	ResponseReply:    "createReply",
	ResponseReplyAll: "createReplyAll",
	ResponseForward:  "createForward",
}

// inlineSendLimit is the attachment size up to which a message is sent in one
// request; larger files have to be uploaded separately.
const inlineSendLimit = 3 << 20

// SendMessage sends a new message (optionally with attachments).
func (c *Client) SendMessage(ctx context.Context, msg DraftMessage, saveToSentItems bool) error {
	if attachmentBytes(msg.Attachments) > inlineSendLimit {
		attachments := msg.Attachments
		msg.Attachments = nil
		var draft Message
		if err := c.do(ctx, http.MethodPost, "/me/messages", c.payload(msg), &draft); err != nil {
			return fmt.Errorf("prepare message: %w", err)
		}
		return c.finishDraft(ctx, draft.ID, nil, attachments)
	}
	payload := map[string]any{"message": msg, "saveToSentItems": saveToSentItems}
	path := "/me/sendMail"
	if c.REST {
		path = "/me/sendmail"
	}
	return c.do(ctx, http.MethodPost, path, c.payload(payload), nil)
}

// SendResponse replies to or forwards a message with everything the user
// entered: recipients, subject, formatted text and attachments. The server
// creates the draft, which keeps the thread, the quoted original and (when
// forwarding) its attachments.
//
// Nil recipient lists and an empty subject keep what the server suggests; an
// empty non-nil list removes those recipients.
func (c *Client) SendResponse(ctx context.Context, kind, id string, msg DraftMessage) error {
	action := createActions[kind]
	if action == "" {
		return fmt.Errorf("unknown response kind %q", kind)
	}
	var draft Message
	if err := c.do(ctx, http.MethodPost, "/me/messages/"+url.PathEscape(id)+"/"+action, map[string]any{}, &draft); err != nil {
		return fmt.Errorf("prepare %s: %w", kind, err)
	}
	patch := map[string]any{}
	if msg.Subject != "" {
		patch["subject"] = msg.Subject
	}
	if msg.Body != nil {
		patch["body"] = withOriginal(*msg.Body, draft.Body)
	}
	for field, list := range map[string][]Recipient{
		"toRecipients": msg.ToRecipients, "ccRecipients": msg.CcRecipients, "bccRecipients": msg.BccRecipients,
	} {
		if list != nil {
			patch[field] = list
		}
	}
	return c.finishDraft(ctx, draft.ID, patch, msg.Attachments)
}

// finishDraft completes and sends a draft this client just created. When
// anything fails the draft is removed again and nothing is sent.
func (c *Client) finishDraft(ctx context.Context, id string, patch map[string]any, attachments []Attachment) error {
	if id == "" {
		return fmt.Errorf("the server did not return a draft")
	}
	path := "/me/messages/" + url.PathEscape(id)
	err := func() error {
		if len(patch) > 0 {
			if err := c.do(ctx, http.MethodPatch, path, c.payload(patch), nil); err != nil {
				return fmt.Errorf("update draft: %w", err)
			}
		}
		for _, att := range attachments {
			if err := c.attach(ctx, path, att); err != nil {
				return fmt.Errorf("attach %q: %w", att.Name, err)
			}
		}
		return nil
	}()
	if err != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		_ = c.DeleteMessage(cleanup, id)
		return err
	}
	// Not cleaned up on failure: after a timeout the message may have been sent.
	return c.do(ctx, http.MethodPost, path+"/send", nil, nil)
}

// payload renders a request body in the casing the endpoint expects.
func (c *Client) payload(v any) any {
	if c.REST {
		return pascalize(v)
	}
	return v
}

var bodyTag = regexp.MustCompile(`(?i)<body[^>]*>`)

// withOriginal puts the user's text above the quoted original.
func withOriginal(own ItemBody, original *ItemBody) ItemBody {
	if original == nil || strings.TrimSpace(original.Content) == "" {
		return own
	}
	if !own.IsHTML() && !original.IsHTML() {
		return ItemBody{ContentType: "text", Content: own.Content + "\n" + original.Content}
	}
	top, quoted := htmlContent(own), htmlContent(*original)
	if at := bodyTag.FindStringIndex(quoted); at != nil {
		return ItemBody{ContentType: "html", Content: quoted[:at[1]] + top + quoted[at[1]:]}
	}
	return ItemBody{ContentType: "html", Content: top + quoted}
}

func htmlContent(b ItemBody) string {
	if b.IsHTML() {
		return b.Content
	}
	text := html.EscapeString(strings.ReplaceAll(b.Content, "\r\n", "\n"))
	return "<div>" + strings.ReplaceAll(text, "\n", "<br>") + "</div>"
}
