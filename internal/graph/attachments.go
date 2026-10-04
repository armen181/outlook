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
	ContentBytes string `json:"contentBytes,omitempty"` // set on send/create only
}

// ListAttachments lists attachment metadata for a message.
func (c *Client) ListAttachments(ctx context.Context, id string) ([]Attachment, error) {
	var page struct {
		Value []Attachment `json:"value"`
	}
	path := "/me/messages/" + url.PathEscape(id) + "/attachments?$select=id,name,contentType,size,isInline"
	if c.REST {
		path = "/me/messages/" + url.PathEscape(id) + "/attachments"
	}
	err := c.do(ctx, http.MethodGet, path, nil, &page)
	if err != nil {
		return nil, err
	}
	return page.Value, nil
}

// DownloadAttachment streams an attachment's bytes to w.
func (c *Client) DownloadAttachment(ctx context.Context, messageID, attachmentID string, w io.Writer) error {
	path := "/me/messages/" + url.PathEscape(messageID) + "/attachments/" + url.PathEscape(attachmentID) + "/$value"
	return c.do(ctx, http.MethodGet, path, nil, w)
}

// FileAttachment builds an attachment payload from raw bytes.
// InlineAttachment builds an image/file shown inside the message body
// (referenced as cid:<contentID> in the HTML).
func InlineAttachment(name, contentType string, data []byte, contentID string) Attachment {
	att := FileAttachment(name, contentType, data)
	att.IsInline = true
	att.ContentID = contentID
	return att
}
func FileAttachment(name, contentType string, data []byte) Attachment {
	return Attachment{
		OdataType:    "#microsoft.graph.fileAttachment",
		Name:         name,
		ContentType:  contentType,
		ContentBytes: base64.StdEncoding.EncodeToString(data),
	}
}
