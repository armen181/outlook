package graph

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

// selectRejected remembers which $select lists a legacy endpoint refused, so
// only the first request of a kind is sent twice.
var selectRejected sync.Map // base URL + field list → true

// getSelected runs a GET that asks only for the given fields. Without a field
// list the legacy Outlook REST API returns complete items, so every refresh of
// a message list would download all message bodies. It wants PascalCase names;
// should a server refuse them, the request is repeated without the list.
func (c *Client) getSelected(ctx context.Context, path string, q url.Values, fields string, headers map[string]string, out any) error {
	if !c.REST {
		q.Set("$select", fields)
		return c.doH(ctx, http.MethodGet, path+"?"+q.Encode(), headers, nil, out)
	}
	q.Del("$select")
	plain := path + "?" + q.Encode()
	key := c.Base + "|" + fields
	if _, rejected := selectRejected.Load(key); rejected {
		return c.doH(ctx, http.MethodGet, plain, headers, nil, out)
	}
	q.Set("$select", pascalFields(fields))
	err := c.doH(ctx, http.MethodGet, path+"?"+q.Encode(), headers, nil, out)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusBadRequest {
		return err
	}
	if retryErr := c.doH(ctx, http.MethodGet, plain, headers, nil, out); retryErr != nil {
		return err // the field list was not the problem
	}
	selectRejected.Store(key, true)
	return nil
}

func pascalFields(fields string) string {
	names := strings.Split(fields, ",")
	for i := range names {
		names[i] = pascalKey(names[i])
	}
	return strings.Join(names, ",")
}
