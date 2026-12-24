package graph

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

// wellKnownFolders are the folders the app treats specially.
var wellKnownFolders = []string{FolderInbox, FolderDrafts, FolderSentItems, FolderDeletedItems, FolderJunkEmail, FolderArchive}

// wellKnownIDs caches folder ids by mailbox: they never change.
var wellKnownIDs sync.Map // mailbox → map[folder id]well-known name

// tagWellKnown fills in WellKnownName. The API only reports it in its beta
// version, so it is derived from the display name in English mailboxes and
// looked up by the well-known name in all others.
func (c *Client) tagWellKnown(ctx context.Context, folders []Folder) {
	byName := map[string]int{}
	for i := range folders {
		if folders[i].WellKnownName != "" {
			return // the server reports it
		}
		name := strings.ToLower(strings.ReplaceAll(folders[i].DisplayName, " ", ""))
		if _, taken := byName[name]; !taken {
			byName[name] = i
		}
	}
	english := true
	for _, name := range wellKnownFolders[:4] {
		if _, ok := byName[name]; !ok {
			english = false
		}
	}
	if english {
		for _, name := range wellKnownFolders {
			if i, ok := byName[name]; ok {
				folders[i].WellKnownName = name
			}
		}
		return
	}
	ids := c.lookupWellKnown(ctx)
	for i := range folders {
		folders[i].WellKnownName = ids[folders[i].ID]
	}
}

func (c *Client) lookupWellKnown(ctx context.Context) map[string]string {
	key := c.Base + "|" + c.mailbox
	if ids, ok := wellKnownIDs.Load(key); ok {
		return ids.(map[string]string)
	}
	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		complete = true
		ids      = map[string]string{}
	)
	for _, name := range wellKnownFolders {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var f Folder
			err := c.getSelected(ctx, "/me/mailFolders/"+name, url.Values{}, "id", nil, &f)
			var apiErr *APIError
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil && f.ID != "":
				ids[f.ID] = name
			case errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound:
				// This mailbox has no such folder.
			case err != nil:
				complete = false
			}
		}()
	}
	wg.Wait()
	if complete {
		wellKnownIDs.Store(key, ids)
	}
	return ids
}
