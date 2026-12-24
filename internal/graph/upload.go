package graph

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// uploadChunk is the size of one upload request. The server accepts less than
// 4 MB at a time.
const uploadChunk = 10 * 320 << 10

// uploadClient sends file contents. Upload addresses carry their own
// authorisation, so the account's access token must not be attached.
var uploadClient = &http.Client{Timeout: 5 * time.Minute}

func (a Attachment) byteSize() int64 {
	return int64(base64.StdEncoding.DecodedLen(len(a.ContentBytes)) - strings.Count(lastN(a.ContentBytes, 2), "="))
}

func lastN(s string, n int) string {
	if len(s) < n {
		return s
	}
	return s[len(s)-n:]
}

func attachmentBytes(list []Attachment) (total int64) {
	for _, a := range list {
		total += a.byteSize()
	}
	return total
}

// attach adds a file to a draft: in one request when it is small, through an
// upload session otherwise.
func (c *Client) attach(ctx context.Context, messagePath string, att Attachment) error {
	size := att.byteSize()
	if size <= inlineSendLimit {
		return c.do(ctx, http.MethodPost, messagePath+"/attachments", c.payload(att), nil)
	}
	item := map[string]any{"attachmentType": "file", "name": att.Name, "size": size}
	if att.IsInline {
		item["isInline"], item["contentId"] = true, att.ContentID
	}
	var session struct {
		UploadURL string `json:"uploadUrl"`
	}
	request := c.payload(map[string]any{"AttachmentItem": item})
	if err := c.do(ctx, http.MethodPost, messagePath+"/attachments/createUploadSession", request, &session); err != nil {
		return err
	}
	if !strings.HasPrefix(session.UploadURL, "https://") && !strings.HasPrefix(c.Base, "http://") {
		return fmt.Errorf("the server returned an unusable upload address")
	}
	return upload(ctx, session.UploadURL, base64.NewDecoder(base64.StdEncoding, strings.NewReader(att.ContentBytes)), size)
}

// upload sends size bytes in chunks, holding only one of them in memory.
func upload(ctx context.Context, target string, data io.Reader, size int64) error {
	buf := make([]byte, uploadChunk)
	for start := int64(0); start < size; {
		n, err := io.ReadFull(data, buf[:min(int64(len(buf)), size-start)])
		if err != nil {
			return fmt.Errorf("read file: %w", err)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, target, bytes.NewReader(buf[:n]))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/octet-stream")
		req.Header.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, start+int64(n)-1, size))
		resp, err := uploadClient.Do(req)
		if err != nil {
			return err
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()
		if resp.StatusCode >= 300 {
			return fmt.Errorf("upload failed: HTTP %d", resp.StatusCode)
		}
		start += int64(n)
	}
	return nil
}
