//go:build linux

package webview

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

const bridgePage = `<!doctype html><html><head><script src="/page.js"></script><script>window.inline = true</script></head><body></body></html>`

const bridgeScript = `(async () => {
	const out = {};
	const r = await fetch('/api/refused', { method: 'POST', body: 'grüße' }).catch((e) => ({ status: String(e), text: () => '', headers: new Headers() }));
	out.status = r.status;
	out.body = await r.text();
	out.header = r.headers.get('X-Test');
	const many = await Promise.all(Array.from({ length: 60 }, (_, i) => fetch('/api/n/' + i).then((x) => x.text())));
	out.many = many.every((v, i) => v === '/api/n/' + i);
	const empty = await fetch('/api/empty');
	out.empty = (await empty.text()) === '';
	for (const url of ['file:///etc/passwd', 'smb://host/share', 'about:blank', 'mailto:a@example.com', 'https://example.com/ok']) {
		window.open(url, '_blank');
	}
	window.bridgeResult = JSON.stringify(out);
})();`

// runBridgeScenario answers a page's requests the way the desktop app does.
func runBridgeScenario() int {
	w := New("bridge-test", 320, 200, Options{})
	defer w.Destroy()
	w.SetAppOrigin("outlookgo://app")
	w.SetSchemeHandler(func(method, uri string, body []byte, finish func(int, http.Header, []byte)) {
		path := strings.TrimPrefix(uri, "outlookgo://app")
		header := http.Header{"Content-Type": {"text/plain; charset=utf-8"}, "X-Test": {"seen"}}
		switch path {
		case "/":
			header.Set("Content-Type", "text/html; charset=utf-8")
			header.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; connect-src 'self'")
			finish(200, header, []byte(bridgePage))
		case "/page.js":
			header.Set("Content-Type", "text/javascript; charset=utf-8")
			finish(200, header, []byte(bridgeScript))
		case "/api/refused":
			finish(422, header, []byte(method+" "+string(body)))
		case "/api/empty":
			finish(200, header, nil)
		default:
			finish(200, header, []byte(path))
		}
	})
	w.Navigate("outlookgo://app/")
	var poll func(int)
	poll = func(attempt int) {
		out := w.EvalJS("window.bridgeResult || ''")
		if out == "" && attempt < 50 {
			w.After(200, func() { poll(attempt + 1) })
			return
		}
		fmt.Printf("BRIDGE %s\nINLINE %s\n", out, w.EvalJS("String(window.inline)"))
		w.After(500, w.Terminate) // let the browser stub finish
	}
	w.After(200, func() { poll(0) })
	w.Run(false)
	return 0
}

// TestSchemeReplies covers what the page sees of the in-process backend.
func TestSchemeReplies(t *testing.T) {
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		t.Skip("no display available")
	}
	binDir, logFile := startStubBrowser(t)
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), childEnv+"=1", "OG_BRIDGE=1", "PATH="+binDir+":"+os.Getenv("PATH"))
	timer := time.AfterFunc(60*time.Second, func() { _ = cmd.Process.Kill() })
	defer timer.Stop()
	raw, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("child: %v\n%s", err, raw)
	}
	var got struct {
		Status any    `json:"status"`
		Body   string `json:"body"`
		Header string `json:"header"`
		Many   bool   `json:"many"`
		Empty  bool   `json:"empty"`
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if rest, ok := strings.CutPrefix(line, "BRIDGE "); ok {
			_ = json.Unmarshal([]byte(rest), &got)
		}
	}
	if got.Status != float64(422) || got.Body != "POST grüße" || got.Header != "seen" {
		t.Errorf("the page saw status %v, body %q, header %q\n%s", got.Status, got.Body, got.Header, raw)
	}
	if !got.Many || !got.Empty {
		t.Errorf("parallel replies intact = %v, empty reply = %v", got.Many, got.Empty)
	}
	if !strings.Contains(string(raw), "INLINE undefined") {
		t.Errorf("the page's content security policy is not applied:\n%s", raw)
	}
	opened, _ := os.ReadFile(logFile)
	for url, want := range map[string]bool{"https://example.com/ok": true, "mailto:a@example.com": true, "file:": false, "smb:": false, "about:": false} {
		if strings.Contains(string(opened), url) != want {
			t.Errorf("opened %q = %v, want %v (log %q)", url, !want, want, opened)
		}
	}
}
