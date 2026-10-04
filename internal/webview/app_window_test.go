//go:build linux

package webview

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// TestMessageBodyRendersInAppWindow is the end-to-end regression test for the
// blank white message pane: the real app (HTTP server + WebKitGTK window) is
// started, a message is opened, and the HTML body frame must actually render
// rather than being replaced by the plain-text fallback.
func TestMessageBodyRendersInAppWindow(t *testing.T) {
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		t.Skip("no display available")
	}
	child := exec.Command(os.Args[0], "-test.run=TestWindowOpenUsesSystemBrowser")
	child.Env = append(os.Environ(),
		childEnv+"=1",
		"OG_APP_WINDOW=1",
		"OG_BROWSER_LOG="+filepath.Join(t.TempDir(), "browser.log"),
	)
	out, err := child.CombinedOutput()
	if err != nil {
		t.Fatalf("app window scenario failed: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "APPFRAME=frame") {
		t.Fatalf("the message body did not render as HTML in the app window:\n%s", out)
	}
	if !strings.Contains(string(out), "APPRESIZE=both") {
		t.Errorf("the message window is not resizable:\n%s", out)
	}
	if !strings.Contains(string(out), "APPFILL=ok") {
		t.Errorf("the message frame does not fill the sheet:\n%s", out)
	}
	// The calendar opens in week view by default (settings.calendar.defaultView).
	if !strings.Contains(string(out), `APPCAL={"weekActive":true,"weekVisible":true,"monthVisible":false}`) {
		t.Errorf("the calendar did not open in week view:\n%s", out)
	}
	// Scrolling to the end loads the next page of messages.
	scroll := regexp.MustCompile(`APPSCROLL=(\d+)->(\d+)`).FindStringSubmatch(string(out))
	if scroll == nil {
		t.Fatalf("scroll result missing:\n%s", out)
	}
	before, _ := strconv.Atoi(scroll[1])
	after, _ := strconv.Atoi(scroll[2])
	if after <= before {
		t.Errorf("infinite scroll did not load more messages (%s -> %s):\n%s", scroll[1], scroll[2], out)
	}
	// Typing in the recipient field suggests addresses, anchored under the field.
	if !strings.Contains(string(out), `"items":1,"visible":true,"anchor":true`) {
		t.Errorf("recipient suggestions did not appear visibly anchored to the field:\n%s", out)
	}
	// Opening the sign-in screen while logged in must offer a way back.
	if !strings.Contains(string(out), `"backVisible":true,"loginVisible":true,"mailVisible":true,"restored":true`) {
		t.Errorf("back-to-mailbox did not work:\n%s", out)
	}
	// Composer: fills the sheet, starts simple, advanced mode reveals tools.
	if !strings.Contains(string(out), `"fills":true`) || !strings.Contains(string(out), `"shown":12`) {
		t.Errorf("composer layout/toolbar wrong:\n%s", out)
	}
	if !strings.Contains(string(out), `APPINLINE={"src":"cid:z9","kept":true}`) {
		t.Errorf("inline image was not rewritten to cid:\n%s", out)
	}
	if !strings.Contains(string(out), `APPATTACH=1 sent=true attachments=1 html=true`) {
		t.Errorf("attachment/send flow wrong:\n%s", out)
	}
	if !strings.Contains(string(out), `"items":1,"visible":true,"anchor":true`) {
		t.Errorf("composer autocomplete did not appear visibly anchored to its field:\n%s", out)
	}
}

// newFakeGraph serves the handful of Graph endpoints the app needs.
var (
	sentMu   sync.Mutex
	lastSent map[string]any
)

func newFakeGraph() *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1.0/me", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"id":"u1","displayName":"Alice","mail":"alice@example.com"}`)
	})
	mux.HandleFunc("/v1.0/me/mailFolders", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"value":[{"id":"inbox","displayName":"Inbox","wellKnownName":"inbox","unreadItemCount":1,"totalItemCount":1}]}`)
	})
	mux.HandleFunc("/v1.0/me/sendMail", func(w http.ResponseWriter, r *http.Request) {
		var sent map[string]any
		_ = json.NewDecoder(r.Body).Decode(&sent)
		sentMu.Lock()
		lastSent = sent
		sentMu.Unlock()
		w.WriteHeader(http.StatusAccepted)
	})
	mux.HandleFunc("/v1.0/me/mailFolders/inbox/messages", func(w http.ResponseWriter, r *http.Request) {
		// Two full pages so the list is scrollable (what the UI loads next).
		if strings.Contains(r.URL.RawQuery, "skiptoken=") {
			fmt.Fprintf(w, `{"value":[%s]}`, fakeMessages("more", 40, "Second page"))
			return
		}
		fmt.Fprintf(w, `{"value":[%s],"@odata.nextLink":"http://%s/v1.0/me/mailFolders/inbox/messages?$skiptoken=2"}`,
			fakeMessages("msg", 40, "Quarterly report"), r.Host)
	})
	mux.HandleFunc("/v1.0/me/messages/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"id":"msg1","subject":"Quarterly report","webLink":"https://outlook.example/x",
			"from":{"emailAddress":{"name":"Bob","address":"bob@example.com"}},
			"toRecipients":[{"emailAddress":{"address":"alice@example.com"}}],
			"receivedDateTime":"2026-01-02T03:04:05Z","isRead":false,"hasAttachments":false,
			"body":{"contentType":"html","content":"<p>Hello <b>Alice</b>, the numbers are in.</p>"}}`)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/messages") {
			fmt.Fprint(w, `{"value":[`+fakeMessage()+`]}`)
			return
		}
		fmt.Fprint(w, `{"value":[]}`)
	})
	srv := httptest.NewServer(mux)
	return srv
}

// fakeMessages renders n messages starting at the given id prefix.
func fakeMessages(prefix string, n int, subject string) string {
	out := make([]string, 0, n)
	for i := 1; i <= n; i++ {
		out = append(out, fmt.Sprintf(`{"id":"%s%d","subject":"%s %d","bodyPreview":"Preview %d",
			"from":{"emailAddress":{"name":"Sender %d","address":"sender%d@example.com"}},
			"toRecipients":[{"emailAddress":{"name":"Alice","address":"alice@example.com"}}],
			"receivedDateTime":"2026-01-02T03:04:05Z","isRead":false,"hasAttachments":false}`,
			prefix, i, subject, i, i, i, i))
	}
	return strings.Join(out, ",")
}

func fakeMessage2() string {
	return `{"id":"msg2","subject":"Second page message","bodyPreview":"More mail",
		"from":{"emailAddress":{"name":"Carol","address":"carol@example.com"}},
		"receivedDateTime":"2026-01-01T03:04:05Z","isRead":true,"hasAttachments":false}`
}

func fakeMessage() string {
	return `{"id":"msg1","subject":"Quarterly report","bodyPreview":"Numbers attached",
		"from":{"emailAddress":{"name":"Bob","address":"bob@example.com"}},
		"toRecipients":[{"emailAddress":{"name":"Alice","address":"alice@example.com"}}],
		"receivedDateTime":"2026-01-02T03:04:05Z","isRead":false,"hasAttachments":false}`
}
