package graph

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/url"
)

// Attachment is a message attachment resource.
type Attachment struct {
	OdataType    string `json:"@odata.type,omitempty"`
	ID           string `json:"id,omitempty"`
	Name         string `json:"name,omitempty"`
	ContentType  string `json:"contentType,omitempty"`
	Size         int64  `json:"size,omitempty"`
	IsInline     bool   `json:"isInline,omitempty"`
	ContentID    string `json:"contentId,omitempty"`    // referenced as cid:<id> when inline
	ContentBytes string `json:"contentBytes,omitempty"` // set on send/create and by GetAttachment
}

// ListAttachments lists attachment metadata for a message.
func (c *Client) ListAttachments(ctx context.Context, id string) ([]Attachment, error) {
	var page struct {
		Value []Attachment `json:"value"`
	}
	path := "/me/messages/" + url.PathEscape(id) + "/attachments"
	err := c.getSelected(ctx, path, url.Values{}, "id,name,contentType,size,isInline", nil, &page)
	if err != nil {
		return nil, err
	}
	return page.Value, nil
}

// GetAttachment fetches one attachment including its content.
func (c *Client) GetAttachment(ctx context.Context, messageID, attachmentID string) (*Attachment, error) {
	var a Attachment
	path := "/me/messages/" + url.PathEscape(messageID) + "/attachments/" + url.PathEscape(attachmentID)
	if err := c.do(ctx, http.MethodGet, path, nil, &a); err != nil {
		return nil, err
	}
	return &a, nil
}

// DownloadAttachment streams an attachment's bytes to w.
func (c *Client) DownloadAttachment(ctx context.Context, messageID, attachmentID string, w io.Writer) error {
	path := "/me/messages/" + url.PathEscape(messageID) + "/attachments/" + url.PathEscape(attachmentID) + "/$value"
	return c.do(ctx, http.MethodGet, path, nil, w)
}

// InlineAttachment builds an image/file shown inside the message body
// (referenced as cid:<contentID> in the HTML).
func InlineAttachment(name, contentType string, data []byte, contentID string) Attachment {
	return EncodedAttachment(name, contentType, base64.StdEncoding.EncodeToString(data), true, contentID)
}

// FileAttachment builds an attachment payload from raw bytes.
func FileAttachment(name, contentType string, data []byte) Attachment {
	return EncodedAttachment(name, contentType, base64.StdEncoding.EncodeToString(data), false, "")
}

// EncodedAttachment builds an attachment payload from base64 data.
func EncodedAttachment(name, contentType, dataBase64 string, inline bool, contentID string) Attachment {
	return Attachment{
		OdataType:    graphAttachmentType,
		Name:         name,
		ContentType:  contentType,
		ContentBytes: dataBase64,
		IsInline:     inline,
		ContentID:    contentID,
	}
}
