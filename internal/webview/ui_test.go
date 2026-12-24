//go:build linux

package webview

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"outlookgo/internal/auth"
	"outlookgo/internal/config"
	"outlookgo/internal/server"
)

// uiScripts drive the page; lib.js is loaded before each of the others.
//
//go:embed testdata/*.js
var uiScripts embed.FS

// uiMailbox is a mailbox with two pages of mail and one eventful message.
func uiMailbox(pictureHits *atomic.Int32) *httptest.Server {
	const v1 = "/v1.0/me/"
	list := func(prefix string, from, n int) string {
		var out []string
		for i := from; i < from+n; i++ {
			out = append(out, fmt.Sprintf(`{"id":"%s%d","subject":"Subject %d","bodyPreview":"Preview","isRead":false,
				"from":{"emailAddress":{"name":"Sender %d","address":"s%d@example.com"}},"receivedDateTime":"%s",
				"toRecipients":[{"emailAddress":{"name":"Reader %d","address":"r@example.com"}}]}`,
				prefix, i, i, i, i, time.Now().Add(-time.Duration(i)*time.Minute).UTC().Format(time.RFC3339), i))
		}
		return strings.Join(out, ",")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/pixel.png", func(http.ResponseWriter, *http.Request) { pictureHits.Add(1) })
	mux.HandleFunc(v1+"mailFolders", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"value":[{"id":"AAinbox","displayName":"Inbox","unreadItemCount":80},{"id":"projects","displayName":"Projects"}]}`)
	})
	mux.HandleFunc(v1+"mailFolders/", func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "projects/"):
			fmt.Fprintf(w, `{"value":[%s]}`, list("p", 1, 1))
		case strings.Contains(r.URL.RawQuery, "skiptoken="):
			fmt.Fprintf(w, `{"value":[%s]}`, list("m", 41, 40))
		default:
			fmt.Fprintf(w, `{"value":[%s],"@odata.nextLink":"http://%s%s?$skiptoken=2"}`, list("m", 1, 40), r.Host, r.URL.Path)
		}
	})
	mux.HandleFunc(v1+"messages/", func(w http.ResponseWriter, r *http.Request) {
		id, action, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, v1+"messages/"), "/")
		switch {
		case action == "attachments" && r.Method == http.MethodGet:
			fmt.Fprint(w, `{"value":[{"id":"a1","name":"report.txt","contentType":"text/plain","size":5}]}`)
		case strings.HasSuffix(action, "$value"):
			fmt.Fprint(w, "hello")
		case strings.HasPrefix(action, "create"):
			fmt.Fprint(w, `{"id":"draft","body":{"contentType":"html","content":"quoted"}}`)
		case action == "send":
			w.WriteHeader(http.StatusAccepted)
		default:
			fmt.Fprintf(w, `{"id":%q,"subject":"Subject","hasAttachments":true,"isRead":false,"receivedDateTime":"2026-01-02T03:04:05Z",
				"from":{"emailAddress":{"name":"Doe, Bob","address":"bob@example.com"}},
				"toRecipients":[{"emailAddress":{"address":"alice@example.com"}},{"emailAddress":{"address":"carol@example.com"}}],
				"ccRecipients":[{"emailAddress":{"address":"dave@example.com"}}],
				"body":{"contentType":"html","content":"<p>Hello</p><img src='http://%s/pixel.png'>"}}`, id, r.Host)
		}
	})
	mux.HandleFunc(v1+"events/", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"id":"e1","subject":"Review","start":{"dateTime":"2026-02-03T15:00:00","timeZone":"UTC"},"end":{"dateTime":"2026-02-03T16:00:00","timeZone":"UTC"}}`)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `{"value":[]}`) })
	return httptest.NewServer(mux)
}

func runUIScenario(name string) int {
	var script []byte
	for _, file := range []string{"lib", name} {
		part, err := uiScripts.ReadFile("testdata/" + file + ".js")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		script = append(script, part...)
	}
	var hits atomic.Int32
	graph := uiMailbox(&hits)
	defer graph.Close()
	os.Setenv("OUTLOOKGO_GRAPH_BASE", graph.URL+"/v1.0")
	cfg := &config.Config{}
	for _, acct := range []config.Account{
		{Name: "work", Email: "alice@example.com", Protocol: config.ProtocolGraph, AuthMethod: config.AuthOAuth, ClientID: "graph"},
		{Name: "second", Email: "carol@example.com", Protocol: config.ProtocolGraph, AuthMethod: config.AuthOAuth, ClientID: "graph"},
		{Name: "imap", Email: "dave@imap.example", Protocol: config.ProtocolIMAP, AuthMethod: config.AuthPassword, IMAPHost: "127.0.0.1", IMAPPort: 1},
	} {
		if name == "ui" && len(cfg.Accounts) == 1 {
			break // most people have one account
		}
		cfg.AddOrUpdate(acct)
		if err := auth.SaveToken(acct.Key(), &auth.Token{AccessToken: "T", RefreshToken: "R", Password: "p", ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
	}
	srv := server.New(cfg)
	srv.SetDownloadsDir(filepath.Join(os.Getenv("OUTLOOKGO_CONFIG_DIR"), "Downloads"))

	w := New("ui-test", 1100, 760, Options{})
	defer w.Destroy()
	w.SetAppOrigin("outlookgo://app")
	var lists int
	handle := srv.SchemeHandler(context.Background())
	w.SetSchemeHandler(func(method, uri string, body []byte, finish func(int, http.Header, []byte)) {
		if strings.Contains(uri, "/api/mail/messages") {
			lists++
		}
		handle(method, uri, body, finish)
	})
	w.Navigate("outlookgo://app/?shell=desktop")
	deadline := time.Now().Add(80 * time.Second)
	var poll func()
	poll = func() {
		out := w.EvalJS("window.uiResults || ''")
		if out == "" && time.Now().Before(deadline) {
			w.After(200, poll)
			return
		}
		fmt.Printf("UI %s\nPICTURES %d\n", out, hits.Load())
		w.Terminate()
	}
	var start func()
	start = func() {
		if w.EvalJS("String(document.querySelectorAll('#message-list .row').length)") != "40" && time.Now().Before(deadline) {
			w.After(100, start)
			return
		}
		w.After(700, func() { // room for a second load that must not happen
			fmt.Printf("LISTS %d\n", lists)
			w.EvalJS(string(script) + "; 'started'")
			poll()
		})
	}
	w.After(200, start)
	w.Run(os.Getenv("OG_TEST_SHOW") != "")
	return 0
}

// TestUserInterface runs testdata/ui.js in the real window.
func TestUserInterface(t *testing.T) {
	raw := runUI(t, "ui")
	if !strings.Contains(raw, "LISTS 1\n") {
		t.Errorf("starting must load the message list exactly once:\n%s", raw)
	}
	// Opened several times, but allowed to load its picture once.
	if !strings.Contains(raw, "PICTURES 1\n") {
		t.Errorf("a picture from the internet must be loaded only on request:\n%s", raw)
	}
}

// TestPageKeepsItsContext runs testdata/context.js: several accounts, slow
// answers and things that happen at the same time.
func TestPageKeepsItsContext(t *testing.T) {
	if raw := runUI(t, "context"); !strings.Contains(raw, "PICTURES 0\n") {
		t.Errorf("a picture from the internet was loaded without being asked for:\n%s", raw)
	}
}

// runUI runs a script in its own process and reports each of its tests.
func runUI(t *testing.T, name string) string {
	t.Helper()
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		t.Skip("no display available")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), childEnv+"=1", "OG_UI="+name, "OUTLOOKGO_CONFIG_DIR="+t.TempDir(), "TZ=America/New_York",
		"XDG_DATA_HOME="+t.TempDir(), "XDG_CACHE_HOME="+t.TempDir())
	timer := time.AfterFunc(95*time.Second, func() { _ = cmd.Process.Kill() })
	defer timer.Stop()
	raw, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("child: %v\n%s", err, raw)
	}
	var results []struct {
		Name   string `json:"name"`
		OK     bool   `json:"ok"`
		Detail string `json:"detail"`
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if rest, ok := strings.CutPrefix(line, "UI "); ok {
			_ = json.Unmarshal([]byte(rest), &results)
		}
	}
	if len(results) == 0 {
		t.Fatalf("no results:\n%s", raw)
	}
	for _, r := range results {
		t.Run(r.Name, func(t *testing.T) {
			if !r.OK {
				t.Error(r.Detail)
			}
		})
	}
	return string(raw)
}
