package auth

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"outlookgo/internal/config"
	"time"
)

// PKCELogin runs the authorization code + PKCE flow with a loopback redirect.
func PKCELogin(ctx context.Context, acct config.Account, scopes []string, redirectURI string, out io.Writer) (*Token, error) {
	session, err := NewPKCESession()
	if err != nil {
		return nil, err
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	defer ln.Close()
	if redirectURI == "" {
		redirectURI = DefaultLoopbackRedirect(ln.Addr().(*net.TCPAddr).Port)
	}
	redirect, err := url.Parse(redirectURI)
	if err != nil {
		return nil, fmt.Errorf("invalid redirect URI: %w", err)
	}
	redirectPath := redirect.Path
	if redirectPath == "" {
		redirectPath = "/"
	}
	if redirect.Hostname() == "localhost" || redirect.Hostname() == "127.0.0.1" {
		if p := redirect.Port(); p != "" {
			// Rebind to the port requested by a fixed redirect URI.
			ln.Close()
			ln, err = net.Listen("tcp", "127.0.0.1:"+p)
			if err != nil {
				return nil, err
			}
		}
	}

	authURL := session.AuthorizeURL(acct, scopes, redirectURI)

	fmt.Fprintf(out, "\nOpen this URL in a browser to sign in:\n\n  %s\n\n", authURL)
	_ = OpenBrowser(authURL)

	codeCh := make(chan string, 1)
	errCh := make(chan error, 1)
	srv := &http.Server{}
	mux := http.NewServeMux()
	mux.HandleFunc(redirectPath, func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("state"); got != session.State {
			http.Error(w, "state mismatch", http.StatusBadRequest)
			errCh <- fmt.Errorf("state mismatch (possible CSRF)")
			return
		}
		if e := r.URL.Query().Get("error"); e != "" {
			desc := r.URL.Query().Get("error_description")
			http.Error(w, "sign-in failed: "+e, http.StatusBadRequest)
			errCh <- fmt.Errorf("sign-in failed: %s: %s", e, desc)
			return
		}
		code := r.URL.Query().Get("code")
		if code == "" {
			http.Error(w, "missing code", http.StatusBadRequest)
			errCh <- fmt.Errorf("redirect contained no authorization code")
			return
		}
		fmt.Fprintln(w, "Sign-in complete. You can close this tab and return to the terminal.")
		codeCh <- code
	})
	srv.Handler = mux
	go func() { _ = srv.Serve(ln) }()
	defer srv.Shutdown(context.Background())

	var code string
	select {
	case code = <-codeCh:
	case err := <-errCh:
		return nil, err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(5 * time.Minute):
		return nil, fmt.Errorf("timed out waiting for the browser sign-in")
	}

	return ExchangePKCECode(ctx, acct, scopes, session, code, redirectURI, session.State)
}
