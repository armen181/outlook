package auth

import (
	"context"
	"outlookgo/internal/config"
	"strings"
	"sync"
)

// refreshLocks serialises token refreshes per account. Every request builds its
// own TokenSource, and identity providers may reject a refresh token that has
// been used before, so parallel refreshes would sign the user out.
var refreshLocks sync.Map // account key → *sync.Mutex

// refreshShared refreshes the account's token once, no matter how many requests
// ask for it: callers that waited pick up the token stored by the first one.
// used is the token the caller found expired or rejected.
func refreshShared(ctx context.Context, acct config.Account, used *Token, scopes []string) (*Token, error) {
	lock, _ := refreshLocks.LoadOrStore(acct.Key(), &sync.Mutex{})
	mu := lock.(*sync.Mutex)
	mu.Lock()
	defer mu.Unlock()

	if stored, err := LoadToken(acct.Key()); err == nil && stored.AccessToken != used.AccessToken {
		if stored.Valid() {
			return stored, nil
		}
		used = stored
	}
	return Refresh(ctx, acct, used, scopes)
}

// grantedScopes drops requested scopes the user never consented to. Asking for
// a new one makes the provider reject the refresh; it is picked up at the next
// sign-in instead.
func grantedScopes(requested []string, granted string) []string {
	have := map[string]bool{}
	for _, s := range strings.Fields(granted) {
		have[scopeName(s)] = true
	}
	var out []string
	resourceScopes := 0
	for _, s := range requested {
		switch scopeName(s) {
		case "offline_access", "openid", "profile":
			out = append(out, s)
		default:
			if have[scopeName(s)] {
				out = append(out, s)
				resourceScopes++
			}
		}
	}
	if resourceScopes == 0 {
		return requested // the provider did not report what it granted
	}
	return out
}

// scopeName is the permission without its resource prefix, which providers
// report inconsistently ("https://graph.microsoft.com/Mail.Send", "Mail.Send").
func scopeName(scope string) string {
	return strings.ToLower(scope[strings.LastIndex(scope, "/")+1:])
}
