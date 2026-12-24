package auth

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"outlookgo/internal/config"
	"strings"
	"sync"
	"testing"
	"time"
)

// refreshServer issues numbered tokens and rejects a refresh token it has
// already replaced, like an identity provider with rotation enabled.
func refreshServer(t *testing.T) (*httptest.Server, func() (int, []string)) {
	t.Helper()
	var mu sync.Mutex
	n, scopes := 0, []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mu.Lock()
		defer mu.Unlock()
		scopes = append(scopes, r.Form.Get("scope"))
		w.Header().Set("Content-Type", "application/json")
		if want := fmt.Sprintf("R%d", n); r.Form.Get("refresh_token") != want {
			fmt.Fprint(w, `{"error":"invalid_grant","error_description":"refresh token already used"}`)
			return
		}
		n++
		fmt.Fprintf(w, `{"access_token":"A%d","refresh_token":"R%d","expires_in":3600}`, n, n)
	}))
	t.Cleanup(srv.Close)
	return srv, func() (int, []string) { mu.Lock(); defer mu.Unlock(); return n, scopes }
}

func TestParallelRequestsRefreshOnce(t *testing.T) {
	t.Setenv("OUTLOOKGO_CONFIG_DIR", t.TempDir())
	srv, stats := refreshServer(t)
	acct := config.Account{Email: "a@example.com", Cloud: srv.URL}
	if err := SaveToken(acct.Key(), &Token{AccessToken: "old", RefreshToken: "R0", ExpiresAt: time.Now().Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		ts := NewTokenSource(acct, GraphScopes()) // every request builds its own
		wg.Add(1)
		go func() {
			defer wg.Done()
			tok, err := ts.AccessToken(context.Background(), false)
			if err != nil {
				errs <- err
			} else if tok != "A1" {
				errs <- fmt.Errorf("token = %q, want A1", tok)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if n, _ := stats(); n != 1 {
		t.Errorf("refreshes = %d, want 1", n)
	}
}

func TestForcedRefreshUsesNewerStoredToken(t *testing.T) {
	t.Setenv("OUTLOOKGO_CONFIG_DIR", t.TempDir())
	srv, stats := refreshServer(t)
	acct := config.Account{Email: "a@example.com", Cloud: srv.URL}
	_ = SaveToken(acct.Key(), &Token{AccessToken: "rejected", RefreshToken: "gone", ExpiresAt: time.Now().Add(time.Hour)})
	ts := NewTokenSource(acct, GraphScopes())
	// Another request (or the CLI) refreshed in the meantime.
	_ = SaveToken(acct.Key(), &Token{AccessToken: "newer", RefreshToken: "R0", ExpiresAt: time.Now().Add(time.Hour)})

	tok, err := ts.AccessToken(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	if tok != "newer" {
		t.Errorf("token = %q, want the stored one", tok)
	}
	if n, _ := stats(); n != 0 {
		t.Errorf("refreshes = %d, want 0", n)
	}
}

func TestRefreshKeepsGrantedScopes(t *testing.T) {
	t.Setenv("OUTLOOKGO_CONFIG_DIR", t.TempDir())
	srv, stats := refreshServer(t)
	acct := config.Account{Email: "a@example.com", Cloud: srv.URL}
	granted := "https://graph.microsoft.com/Mail.ReadWrite https://graph.microsoft.com/Mail.Send"

	// Asking for a scope that was never consented to makes the provider reject
	// the refresh, which would sign existing users out after an update.
	if _, err := Refresh(context.Background(), acct, &Token{RefreshToken: "R0", Scope: granted}, GraphScopes()); err != nil {
		t.Fatal(err)
	}
	_, scopes := stats()
	if got := scopes[0]; strings.Contains(got, "Calendars.ReadWrite") || !strings.Contains(got, "Mail.Send") || !strings.Contains(got, "offline_access") {
		t.Errorf("refresh scope = %q", got)
	}
}

func TestGraphScopesIncludeCalendar(t *testing.T) {
	if got := strings.Join(GraphScopes(), " "); !strings.Contains(got, "https://graph.microsoft.com/Calendars.ReadWrite") {
		t.Errorf("scopes = %q, want calendar access", got)
	}
}

func TestTokenRequestsTimeOut(t *testing.T) {
	if oauthHTTPClient.Timeout <= 0 {
		t.Error("sign-in requests have no timeout")
	}
}
