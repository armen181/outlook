package graph

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// APIError is a Graph error response.
type APIError struct {
	Status  int
	Code    string
	Message string
}

// ListOptions tunes message listing.
type ListOptions struct {
	Folder     string // folder ID or well-known name
	Top        int
	UnreadOnly bool
	Search     string
	Select     string
}

const defaultMessageSelect = "id,subject,from,receivedDateTime,isRead,hasAttachments,bodyPreview,conversationId,importance,webLink"

// ListMessages returns messages from a folder, newest first.
func (c *Client) ListMessages(ctx context.Context, opts ListOptions) ([]Message, error) {
	msgs, _, err := c.ListMessagesPage(ctx, opts)
	return msgs, err
}

// SearchMessages searches the whole mailbox.
func (c *Client) SearchMessages(ctx context.Context, query string, top int) ([]Message, error) {
	if top <= 0 {
		top = 25
	}
	q := url.Values{}
	q.Set("$top", strconv.Itoa(top))
	if !c.REST {
		q.Set("$select", defaultMessageSelect)
	}
	q.Set("$search", `"`+strings.ReplaceAll(query, `"`, `\"`)+`"`)
	path := "/me/messages?" + q.Encode()
	var page struct {
		Value    []Message `json:"value"`
		NextLink string    `json:"@odata.nextLink"`
	}
	if err := c.do(ctx, http.MethodGet, path, nil, &page); err != nil {
		return nil, err
	}
	return page.Value, nil
}

// GetMessage fetches a single message including body.
func (c *Client) GetMessage(ctx context.Context, id string) (*Message, error) {
	var m Message
	if err := c.do(ctx, http.MethodGet, "/me/messages/"+url.PathEscape(id), nil, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// SendMessage sends a new message (optionally with attachments).
func (c *Client) SendMessage(ctx context.Context, msg DraftMessage, saveToSentItems bool) error {
	payload := map[string]any{
		"message":         msg,
		"saveToSentItems": saveToSentItems,
	}
	if c.REST {
		payload = map[string]any{
			"Message":         msg,
			"SaveToSentItems": saveToSentItems,
		}
		return c.do(ctx, http.MethodPost, "/me/sendmail", pascalize(payload), nil)
	}
	return c.do(ctx, http.MethodPost, "/me/sendMail", payload, nil)
}

// Reply replies to a message. When all is true it replies to all recipients.
func (c *Client) Reply(ctx context.Context, id, comment string, all bool) error {
	action := "reply"
	if all {
		action = "replyAll"
	}
	body := map[string]any{"comment": comment}
	if c.REST {
		if all {
			action = "replyall"
		}
		body = pascalizeMap(body)
	}
	return c.do(ctx, http.MethodPost, "/me/messages/"+url.PathEscape(id)+"/"+action, body, nil)
}

// Forward forwards a message.
func (c *Client) Forward(ctx context.Context, id, comment string, to []string) error {
	recips := make([]Recipient, 0, len(to))
	for _, addr := range to {
		recips = append(recips, Recipient{EmailAddress: EmailAddress{Address: addr}})
	}
	payload := map[string]any{"comment": comment, "toRecipients": recips}
	if c.REST {
		payload = pascalizeMap(payload)
	}
	return c.do(ctx, http.MethodPost, "/me/messages/"+url.PathEscape(id)+"/forward", payload, nil)
}

// MoveMessage moves a message to a destination folder.
func (c *Client) MoveMessage(ctx context.Context, id, destination string) (*Message, error) {
	body := map[string]any{"destinationId": destination}
	if c.REST {
		body = map[string]any{"DestinationId": destination}
	}
	var m Message
	err := c.do(ctx, http.MethodPost, "/me/messages/"+url.PathEscape(id)+"/move", body, &m)
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// DeleteMessage deletes a message.
func (c *Client) DeleteMessage(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/me/messages/"+url.PathEscape(id), nil, nil)
}

// SetRead updates the isRead flag.
func (c *Client) SetRead(ctx context.Context, id string, read bool) error {
	body := map[string]any{"isRead": read}
	if c.REST {
		body = pascalizeMap(body)
	}
	return c.do(ctx, http.MethodPatch, "/me/messages/"+url.PathEscape(id), body, nil)
}
