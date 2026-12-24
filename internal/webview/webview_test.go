//go:build linux

package webview

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// GTK requires the process's main thread, which `go test` does not use for
// test functions. The GTK scenario therefore runs from TestMain in a
// re-executed copy of the test binary (child mode).
const childEnv = "OG_WEBVIEW_CHILD"

func TestMain(m *testing.M) {
	if os.Getenv(childEnv) == "1" {
		if name := os.Getenv("OG_UI"); name != "" {
			os.Exit(runUIScenario(name))
		}
		if os.Getenv("OG_LIFECYCLE") == "1" {
			os.Exit(runLifecycleScenario())
		}
		if os.Getenv("OG_BRIDGE") == "1" {
			os.Exit(runBridgeScenario())
		}
		if os.Getenv("OG_APP_WINDOW") == "1" {
			os.Exit(runAppWindowScenario())
		}
		os.Exit(runGTKScenario())
	}
	os.Exit(m.Run())
}

// runGTKScenario opens an embedded view against OG_PAGE_URL, and reports
// whether the window.open() there reached the stub browser. Runs in the child
// on the process main thread (GTK requirement).
func runGTKScenario() int {
	pageURL := os.Getenv("OG_PAGE_URL")
	logFile := os.Getenv("OG_BROWSER_LOG")
	if pageURL == "" || logFile == "" {
		fmt.Fprintln(os.Stderr, "missing OG_PAGE_URL/OG_BROWSER_LOG")
		return 2
	}
	w := New("webview-test", 320, 200, Options{})
	defer w.Destroy()
	w.SetAppOrigin(pageURL)
	if captureFile := os.Getenv("OG_CAPTURE_LOG"); captureFile != "" {
		w.SetAuthCapture(func(uri string) {
			_ = os.WriteFile(captureFile, []byte(uri), 0o600)
		})
	}
	w.Navigate(pageURL)

	// Watch for the browser stub, then end the GTK main loop.
	waitSeconds := 15
	if v := os.Getenv("OG_WAIT_SECONDS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			waitSeconds = n
		}
	}
	// og_eval scenario: wait for the page's frame to report it rendered.
	if os.Getenv("OG_MATRIX") == "1" {
		var probe func(int)
		probe = func(attempt int) {
			done := strings.TrimSpace(w.EvalJS("String(window.__done === true)")) == "true"
			if done || attempt >= 16 {
				fmt.Printf("MATRIX %s\n", w.EvalJS("String(JSON.stringify(window.__results||{}))"))
			}
			w.After(500, func() { probe(attempt + 1) })
		}
		w.After(600, func() { probe(0) })
	}

	// Exercise repeated cross-thread navigation (the path that used to free a
	// pending URI twice and abort the process).
	if os.Getenv("OG_LOAD_THREAD") == "1" {
		go func() {
			for i := 1; i <= 3; i++ {
				time.Sleep(700 * time.Millisecond)
				w.LoadFromThread(pageURL + "?reload=" + strconv.Itoa(i))
			}
		}()
	}

	go func() {
		deadline := time.Now().Add(time.Duration(waitSeconds) * time.Second)
		captureFile := os.Getenv("OG_CAPTURE_LOG")
		for time.Now().Before(deadline) {
			if data, err := os.ReadFile(logFile); err == nil && len(strings.TrimSpace(string(data))) > 0 {
				break
			}
			if captureFile != "" {
				if data, err := os.ReadFile(captureFile); err == nil && len(strings.TrimSpace(string(data))) > 0 {
					break
				}
			}
			time.Sleep(100 * time.Millisecond)
		}
		time.Sleep(300 * time.Millisecond) // let the spawn land
		w.Terminate()
	}()

	w.Run(false) // stay hidden — no window flashes on the desktop
	return 0
}

// startStubBrowser writes a stub xdg-open (earlier on PATH) that logs the
// URLs it receives, so tests never touch the real browser.
func startStubBrowser(t *testing.T) (binDir, logFile string) {
	t.Helper()
	binDir = t.TempDir()
	logFile = filepath.Join(binDir, "opened.log")
	script := "#!/bin/sh\necho \"$@\" >> " + logFile + "\n"
	if err := os.WriteFile(filepath.Join(binDir, "xdg-open"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return binDir, logFile
}

// runChild re-executes this test binary so GTK runs on the main thread.
func runChild(t *testing.T, pageURL, binDir, logFile, waitSeconds string) {
	t.Helper()
	runChildCapture(t, pageURL, binDir, logFile, waitSeconds, "")
}

// runChildCapture re-executes the test binary; when captureFile is set the
// child registers an auth-capture callback writing to it.
func runChildCapture(t *testing.T, pageURL, binDir, logFile, waitSeconds, captureFile string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=TestWindowOpenUsesSystemBrowser")
	env := append(os.Environ(),
		childEnv+"=1",
		"OG_PAGE_URL="+pageURL,
		"OG_BROWSER_LOG="+logFile,
		"PATH="+binDir+":"+os.Getenv("PATH"),
		"OG_WAIT_SECONDS="+waitSeconds,
	)
	if captureFile != "" {
		env = append(env, "OG_CAPTURE_LOG="+captureFile)
	}
	if os.Getenv("OG_LOAD_THREAD") == "1" {
		env = append(env, "OG_LOAD_THREAD=1")
	}
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("child webview scenario failed: %v\n%s", err, out)
	}
}

// TestWindowOpenUsesSystemBrowser verifies that window.open()/target=_blank
// from the embedded view is handed to the system browser instead of being
// silently dropped (the "sign-in button does nothing" bug).
func TestWindowOpenUsesSystemBrowser(t *testing.T) {
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		t.Skip("no display available")
	}
	stubDir, logFile := startStubBrowser(t)

	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><body><script>
			window.open('https://example.com/og-open-test', '_blank');
		</script>ok</body></html>`)
	}))
	defer page.Close()

	runChild(t, page.URL, stubDir, logFile, "15")

	data, err := os.ReadFile(logFile)
	if err != nil || !strings.Contains(string(data), "https://example.com/og-open-test") {
		t.Fatalf("system browser was not launched with the URL; stub log = %q err=%v", string(data), err)
	}
}

// TestIgnoredSchemesAreNotOpened guards against launching the browser for
// about:/data: popups (e.g. the pre-opened blank tab the UI uses).
func TestIgnoredSchemesAreNotOpened(t *testing.T) {
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		t.Skip("no display available")
	}
	stubDir, logFile := startStubBrowser(t)

	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><body><script>window.open('about:blank', '_blank');</script>ok</body></html>`)
	}))
	defer page.Close()

	runChild(t, page.URL, stubDir, logFile, "3")

	if data, err := os.ReadFile(logFile); err == nil && len(strings.TrimSpace(string(data))) > 0 {
		t.Fatalf("about:blank should not open a browser; stub log = %q", string(data))
	}
}

// TestAppRedirectIsIntercepted verifies the Android-style flow: a navigation to
// the app's own msauth:// redirect is captured by the shell (and never handed
// to the system browser), while Microsoft sign-in hosts stay in the window.
func TestAppRedirectIsIntercepted(t *testing.T) {
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		t.Skip("no display available")
	}
	stubDir, logFile := startStubBrowser(t)
	captureFile := filepath.Join(t.TempDir(), "captured.txt")

	redirect := "msauth://com.microsoft.office.outlook/fcg80qvoM1YMKJZibjBwQcDfOno%3D?code=THECODE&state=THESTATE"
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<html><body><script>window.location = %q;</script>ok</body></html>`, redirect)
	}))
	defer page.Close()

	runChildCapture(t, page.URL, stubDir, logFile, "15", captureFile)

	data, err := os.ReadFile(captureFile)
	if err != nil {
		t.Fatalf("the msauth redirect was not captured: %v", err)
	}
	if !strings.Contains(string(data), "code=THECODE") {
		t.Fatalf("captured %q", string(data))
	}
	if browser, err := os.ReadFile(logFile); err == nil && strings.Contains(string(browser), "msauth://") {
		t.Fatalf("the redirect must not go to the system browser: %q", string(browser))
	}
}

// TestRepeatedThreadNavigationsDoNotCrash guards the login-completion path: the
// shell navigates the window from a cgo callback, and doing that repeatedly
// used to double-free the pending URI (SIGABRT "double free or corruption").
func TestRepeatedThreadNavigationsDoNotCrash(t *testing.T) {
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		t.Skip("no display available")
	}
	t.Setenv("OG_LOAD_THREAD", "1")
	stubDir, logFile := startStubBrowser(t)

	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><body>ok</body></html>`)
	}))
	defer page.Close()

	runChild(t, page.URL, stubDir, logFile, "6")
}
