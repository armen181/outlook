//go:build linux

package webview

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// messageFrameMatrix is the page used to find out how WebKitGTK renders
// message bodies. It builds several frame variants and records, for each,
// whether it loaded and whether its content is readable.
const messageFrameMatrix = `<html><body><script>
window.__results = {};
function record(name, value) { window.__results[name] = value; }

function variant(name, frame, readable) {
  frame.setAttribute('referrerpolicy', 'no-referrer');
  frame.addEventListener('load', () => {
    let text = 'unreadable';
    if (readable) {
      try { text = (frame.contentDocument.body.innerText || '').trim().slice(0, 20); }
      catch (e) { text = 'blocked'; }
    }
    record(name, 'loaded:' + text);
  });
  document.body.appendChild(frame);
}

const doc = '<!doctype html><html><head><meta charset="utf-8"></head><body><p>HELLO-BODY</p></body></html>';

// 1. plain srcdoc
const f1 = document.createElement('iframe');
f1.srcdoc = doc;
variant('srcdoc', f1, true);

// 2. sandboxed srcdoc
const f2 = document.createElement('iframe');
f2.setAttribute('sandbox', '');
f2.srcdoc = doc;
variant('srcdoc-sandboxed', f2, false);

// 3. plain blob
const f3 = document.createElement('iframe');
f3.src = URL.createObjectURL(new Blob([doc], { type: 'text/html' }));
variant('blob', f3, true);

// 4. sandboxed blob
const f4 = document.createElement('iframe');
f4.setAttribute('sandbox', '');
f4.src = URL.createObjectURL(new Blob([doc], { type: 'text/html' }));
variant('blob-sandboxed', f4, false);

// 5. sandboxed blob with allow-same-origin
const f5 = document.createElement('iframe');
f5.setAttribute('sandbox', 'allow-same-origin');
f5.src = URL.createObjectURL(new Blob([doc], { type: 'text/html' }));
variant('blob-sandboxed-sameorigin', f5, true);

// 6. srcdoc with allow-same-origin
const f6 = document.createElement('iframe');
f6.setAttribute('sandbox', 'allow-same-origin');
f6.srcdoc = doc;
variant('srcdoc-sandboxed-sameorigin', f6, true);

setTimeout(() => { window.__done = true; }, 3000);
</script></body></html>`

// TestMessageFrameMatrix prints how each frame variant behaves in WebKitGTK and
// asserts that the variant the app uses (blob with allow-same-origin scripts
// disabled) actually renders.
func TestMessageFrameMatrix(t *testing.T) {
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		t.Skip("no display available")
	}
	// The policy the app itself serves.
	csp := "default-src 'self'; script-src 'self' 'unsafe-inline'; frame-src 'self' about: data: blob:;"
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", csp)
		fmt.Fprint(w, messageFrameMatrix)
	}))
	defer page.Close()

	out := runChildMatrix(t, page.URL)
	t.Logf("frame matrix: %s", strings.TrimSpace(out))

	// The app renders message bodies in a sandboxed blob: frame; it must load.
	if !strings.Contains(out, `"blob-sandboxed":"loaded:`) {
		t.Fatalf("sandboxed blob frame did not load in WebKitGTK: %s", out)
	}
	if !strings.Contains(out, `"srcdoc-sandboxed":"loaded:`) {
		t.Errorf("sandboxed srcdoc frame did not load: %s", out)
	}
}

// runChildMatrix renders the matrix in a child WebKitGTK process and returns
// its printed results.
func runChildMatrix(t *testing.T, pageURL string) string {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=TestWindowOpenUsesSystemBrowser")
	cmd.Env = append(os.Environ(),
		childEnv+"=1",
		"OG_PAGE_URL="+pageURL,
		"OG_MATRIX=1",
		"OG_BROWSER_LOG="+filepath.Join(t.TempDir(), "browser.log"),
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("matrix child failed: %v\n%s", err, out)
	}
	return string(out)
}
