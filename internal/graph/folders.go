package graph

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"strings"
)

// Folder is a Graph mailFolder resource.
type Folder struct {
	WellKnownName    string `json:"wellKnownName,omitempty"`
	ID               string `json:"id"`
	DisplayName      string `json:"displayName"`
	ParentFolderID   string `json:"parentFolderId,omitempty"`
	ChildFolderCount int    `json:"childFolderCount,omitempty"`
	TotalItemCount   int    `json:"totalItemCount,omitempty"`
	UnreadItemCount  int    `json:"unreadItemCount,omitempty"`
}

// User is a Graph user resource.
type User struct {
	ID                string `json:"id,omitempty"`
	DisplayName       string `json:"displayName,omitempty"`
	Mail              string `json:"mail,omitempty"`
	UserPrincipalName string `json:"userPrincipalName,omitempty"`
}

// ListFolders returns all mail folders (top-level plus nested children).
func (c *Client) ListFolders(ctx context.Context) ([]Folder, error) {
	var out []Folder
	path := "/me/mailFolders?$top=100&$select=id,displayName,parentFolderId,childFolderCount,totalItemCount,unreadItemCount"
	if c.REST {
		path = "/me/mailFolders?$top=100"
	}
	seen := map[string]bool{}
	for path != "" {
		var page struct {
			Value    []Folder `json:"value"`
			NextLink string   `json:"@odata.nextLink"`
		}
		if err := c.do(ctx, http.MethodGet, path, nil, &page); err != nil {
			return nil, err
		}
		for _, f := range page.Value {
			if !seen[f.ID] {
				seen[f.ID] = true
				out = append(out, f)
				if f.ChildFolderCount > 0 {
					children, err := c.listChildFolders(ctx, f.ID)
					if err == nil {
						for _, ch := range children {
							if !seen[ch.ID] {
								seen[ch.ID] = true
								out = append(out, ch)
							}
						}
					}
				}
			}
		}
		path = page.NextLink
	}
	c.tagWellKnown(ctx, out)
	sortFolders(out)
	return out, nil
}

// folderRank orders the mailbox the way people expect: Inbox first, then the
// everyday folders, then everything else alphabetically.
func folderRank(f Folder) int {
	key := strings.ToLower(f.WellKnownName)
	if key == "" {
		key = strings.ToLower(strings.ReplaceAll(f.DisplayName, " ", ""))
	}
	switch key {
	case "inbox":
		return 0
	case "drafts":
		return 1
	case "sentitems", "sent":
		return 2
	case "deleteditems", "deleted":
		return 3
	case "archive":
		return 4
	case "junkemail", "junk":
		return 5
	default:
		return 100
	}
}
func sortFolders(out []Folder) {
	sort.SliceStable(out, func(i, j int) bool {
		ri, rj := folderRank(out[i]), folderRank(out[j])
		if ri != rj {
			return ri < rj
		}
		return strings.ToLower(out[i].DisplayName) < strings.ToLower(out[j].DisplayName)
	})
}
func (c *Client) listChildFolders(ctx context.Context, parentID string) ([]Folder, error) {
	path := "/me/mailFolders/" + url.PathEscape(parentID) + "/childFolders?$top=100" +
		"&$select=id,displayName,parentFolderId,childFolderCount,totalItemCount,unreadItemCount"
	if c.REST {
		path = "/me/mailFolders/" + url.PathEscape(parentID) + "/childFolders?$top=100"
	}
	var page struct {
		Value    []Folder `json:"value"`
		NextLink string   `json:"@odata.nextLink"`
	}
	if err := c.do(ctx, http.MethodGet, path, nil, &page); err != nil {
		return nil, err
	}
	return page.Value, nil
}
