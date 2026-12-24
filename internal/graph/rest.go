package graph

import (
	"encoding/json"
	"os"
	"strings"

	"outlookgo/internal/auth"
	"outlookgo/internal/config"
)

// OutlookRESTBase returns the legacy Outlook REST v2 endpoint for a cloud.
func OutlookRESTBase(cloud string) string {
	switch strings.ToLower(cloud) {
	case "us", "gov":
		return "https://outlook.office365.us/api/v2.0"
	default:
		return "https://outlook.office365.com/api/v2.0"
	}
}

// NewClientFor builds a client for an account, choosing Microsoft Graph or the
// legacy Outlook REST API according to the account's sign-in identity/resource.
// OUTLOOKGO_GRAPH_BASE overrides the endpoint (sovereign clouds, tests).
func NewClientFor(acct config.Account) *Client {
	base := BaseURL
	rest := false
	if auth.ResourceFor(acct) == auth.ResourceOutlook {
		base = OutlookRESTBase(acct.Cloud)
		rest = true
	}
	if env := os.Getenv("OUTLOOKGO_GRAPH_BASE"); env != "" {
		base = strings.TrimRight(env, "/")
	}
	return &Client{hc: auth.NewHTTPClient(acct, auth.ScopesFor(acct)), mailbox: acct.Key(), Base: base, REST: rest}
}

// restAttachmentType is the legacy attachment discriminator.
const (
	graphAttachmentType = "#microsoft.graph.fileAttachment"
	restAttachmentType  = "#Microsoft.OutlookServices.FileAttachment"
)

// pascalize converts a value to the PascalCase JSON shape the legacy Outlook
// REST API expects ({"subject":…} → {"Subject":…}, recursively).
func pascalize(v any) any {
	data, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var decoded any
	if err := json.Unmarshal(data, &decoded); err != nil {
		return v
	}
	return pascalizeValue(decoded)
}

func pascalizeValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			if k == "@odata.type" {
				if s, ok := val.(string); ok && s == graphAttachmentType {
					out[k] = restAttachmentType
					continue
				}
			}
			out[pascalKey(k)] = pascalizeValue(val)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = pascalizeValue(val)
		}
		return out
	default:
		return v
	}
}

// pascalizeMap is pascalize for body maps (always returns a map).
func pascalizeMap(v any) map[string]any {
	if m, ok := pascalize(v).(map[string]any); ok {
		return m
	}
	return map[string]any{}
}

func pascalKey(k string) string {
	if k == "" || k[0] == '@' || k[0] == '$' {
		return k
	}
	return strings.ToUpper(k[:1]) + k[1:]
}
