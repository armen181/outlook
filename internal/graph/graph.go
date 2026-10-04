// Package graph is a Microsoft Graph v1.0 mail client.
package graph

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// BaseURL is the Microsoft Graph v1.0 endpoint.
const BaseURL = "https://graph.microsoft.com/v1.0"

// Well-known folder names accepted wherever a folder ID is expected.
const (
	FolderInbox               = "inbox"
	FolderDrafts              = "drafts"
	FolderSentItems           = "sentitems"
	FolderDeletedItems        = "deleteditems"
	FolderJunkEmail           = "junkemail"
	FolderArchive             = "archive"
	FolderOutbox              = "outbox"
	FolderConversationHistory = "conversationhistory"
)

// EmailAddress is a Graph email address.
type EmailAddress struct {
	Name    string `json:"name,omitempty"`
	Address string `json:"address"`
}

// Recipient wraps an email address.
type Recipient struct {
	EmailAddress EmailAddress `json:"emailAddress"`
}

// ItemBody is a message body.
type ItemBody struct {
	ContentType string `json:"contentType"` // text or html
	Content     string `json:"content"`
}

// IsHTML reports whether the body is HTML. Microsoft Graph reports "html"
// while the legacy Outlook REST API reports "HTML", so the check is
// case-insensitive.
func (b *ItemBody) IsHTML() bool {
	return b != nil && strings.EqualFold(b.ContentType, "html")
}

// FollowupFlag is the message flag state.
type FollowupFlag struct {
	FlagStatus string `json:"flagStatus"` // flagged, complete, notFlagged
}

// Message is a Graph message resource.
type Message struct {
	ID                      string        `json:"id,omitempty"`
	Subject                 string        `json:"subject,omitempty"`
	BodyPreview             string        `json:"bodyPreview,omitempty"`
	Body                    *ItemBody     `json:"body,omitempty"`
	From                    *Recipient    `json:"from,omitempty"`
	Sender                  *Recipient    `json:"sender,omitempty"`
	ToRecipients            []Recipient   `json:"toRecipients,omitempty"`
	CcRecipients            []Recipient   `json:"ccRecipients,omitempty"`
	BccRecipients           []Recipient   `json:"bccRecipients,omitempty"`
	ReplyTo                 []Recipient   `json:"replyTo,omitempty"`
	ReceivedDateTime        string        `json:"receivedDateTime,omitempty"`
	SentDateTime            string        `json:"sentDateTime,omitempty"`
	IsRead                  *bool         `json:"isRead,omitempty"`
	HasAttachments          *bool         `json:"hasAttachments,omitempty"`
	Importance              string        `json:"importance,omitempty"`
	ConversationID          string        `json:"conversationId,omitempty"`
	InternetMessageID       string        `json:"internetMessageId,omitempty"`
	WebLink                 string        `json:"webLink,omitempty"`
	Categories              []string      `json:"categories,omitempty"`
	Flag                    *FollowupFlag `json:"flag,omitempty"`
	Attachments             []Attachment  `json:"attachments,omitempty"`
	InferenceClassification string        `json:"inferenceClassification,omitempty"`
}

// DraftMessage is the payload for creating/sending messages.
type DraftMessage struct {
	Subject       string       `json:"subject,omitempty"`
	Body          *ItemBody    `json:"body,omitempty"`
	ToRecipients  []Recipient  `json:"toRecipients,omitempty"`
	CcRecipients  []Recipient  `json:"ccRecipients,omitempty"`
	BccRecipients []Recipient  `json:"bccRecipients,omitempty"`
	Attachments   []Attachment `json:"attachments,omitempty"`
}

type odataError struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (e *APIError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("graph: HTTP %d %s: %s", e.Status, e.Code, e.Message)
	}
	return fmt.Sprintf("graph: HTTP %d: %s", e.Status, e.Message)
}

// ListMessagesPage returns one page of messages plus the cursor for the next
// page (empty when this was the last page).
func (c *Client) ListMessagesPage(ctx context.Context, opts ListOptions) ([]Message, string, error) {
	if opts.Top <= 0 || opts.Top > 1000 {
		opts.Top = 25
	}
	selectFields := opts.Select
	if selectFields == "" {
		selectFields = defaultMessageSelect
	}
	folder := opts.Folder
	if folder == "" {
		folder = FolderInbox
	}

	q := url.Values{}
	q.Set("$top", strconv.Itoa(opts.Top))
	if !c.REST {
		q.Set("$select", selectFields)
	}

	if opts.Search != "" {
		q.Set("$search", `"`+strings.ReplaceAll(opts.Search, `"`, `\"`)+`"`)
	} else if c.REST {
		q.Set("$orderby", "ReceivedDateTime desc")
		if opts.UnreadOnly {
			q.Set("$filter", "IsRead eq false")
		}
	} else {
		q.Set("$orderby", "receivedDateTime desc")
		if opts.UnreadOnly {
			q.Set("$filter", "isRead eq false")
		}
	}

	path := "/me/mailFolders/" + url.PathEscape(folder) + "/messages?" + q.Encode()
	var page struct {
		Value    []Message `json:"value"`
		NextLink string    `json:"@odata.nextLink"`
	}
	if err := c.do(ctx, http.MethodGet, path, nil, &page); err != nil {
		return nil, "", err
	}
	return page.Value, page.NextLink, nil
}

// FetchMessagesPage follows an @odata.nextLink cursor returned by a previous
// page request. The URL must belong to this client's endpoint.
func (c *Client) FetchMessagesPage(ctx context.Context, nextURL string) ([]Message, string, error) {
	if !c.ValidPageURL(nextURL) {
		return nil, "", fmt.Errorf("paging cursor does not belong to this mailbox endpoint")
	}
	var page struct {
		Value    []Message `json:"value"`
		NextLink string    `json:"@odata.nextLink"`
	}
	if err := c.do(ctx, http.MethodGet, nextURL, nil, &page); err != nil {
		return nil, "", err
	}
	return page.Value, page.NextLink, nil
}

// ValidPageURL reports whether a paging cursor points at this client's API.
func (c *Client) ValidPageURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return false
	}
	base, err := url.Parse(c.Base)
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Scheme, base.Scheme) && strings.EqualFold(u.Host, base.Host)
}
