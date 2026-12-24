package server

import (
	"context"
	"encoding/base64"
	"outlookgo/internal/graph"
	"outlookgo/internal/mailhtml"
)

const (
	maxPictureBytes  = 2 << 20 // per embedded picture
	maxPicturesBytes = 8 << 20 // per message
)

// embedPictures replaces references to attached pictures (cid:…) by the
// pictures themselves, so the message can be shown on its own and offline. It
// also returns the ids of the attachments that are visible in the text now.
func embedPictures(ctx context.Context, client *graph.Client, messageID, html string, atts []graph.Attachment) (string, map[string]bool) {
	budget := int64(maxPicturesBytes)
	wanted := mailhtml.PictureIDs(html)
	addresses, shown := map[string]string{}, map[string]bool{}
	for _, a := range atts {
		if len(wanted) == 0 {
			break
		}
		pictureType, ok := mailhtml.PictureType(a.ContentType)
		if !a.IsInline || !ok || a.Size > maxPictureBytes || a.Size > budget {
			continue
		}
		// The list does not contain the reference; each picture is fetched whole.
		full, err := client.GetAttachment(ctx, messageID, a.ID)
		if err != nil || !wanted[mailhtml.PictureID(full.ContentID)] {
			continue // the message is still readable without it
		}
		if _, err := base64.StdEncoding.DecodeString(full.ContentBytes); err != nil {
			continue
		}
		id := mailhtml.PictureID(full.ContentID)
		delete(wanted, id)
		addresses[id] = "data:" + pictureType + ";base64," + full.ContentBytes
		shown[a.ID] = true
		budget -= a.Size
	}
	return mailhtml.ReplacePictures(html, addresses), shown
}
