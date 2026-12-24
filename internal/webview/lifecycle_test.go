//go:build linux

package webview

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// webProcesses returns the ids of the web processes this process started.
func webProcesses() (pids []int) {
	stats, _ := filepath.Glob("/proc/[0-9]*/stat")
	for _, path := range stats {
		data, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(data), "(WebKitWebProces") {
			continue
		}
		fields := strings.Fields(string(data[strings.LastIndexByte(string(data), ')')+1:]))
		if len(fields) > 1 && fields[1] == strconv.Itoa(os.Getpid()) && fields[0] != "Z" {
			pid, _ := strconv.Atoi(filepath.Base(filepath.Dir(path)))
			pids = append(pids, pid)
		}
	}
	return pids
}

// runLifecycleScenario hides, unloads, restores and crashes the page.
func runLifecycleScenario() int {
	w := New("lifecycle-test", 320, 200, Options{})
	defer w.Destroy()
	w.SetAppOrigin("outlookgo://app")
	w.SetSchemeHandler(func(_, uri string, _ []byte, finish func(int, http.Header, []byte)) {
		finish(200, http.Header{"Content-Type": {"text/html"}}, []byte("<html><body>page "+strings.TrimPrefix(uri, "outlookgo://app/")+"</body></html>"))
	})
	w.OnVisibility(func(v bool) { fmt.Printf("VISIBLE %v\n", v) })

	// until waits for cond on the GTK thread, then goes on.
	var until func(name string, cond func() bool, next func())
	until = func(name string, cond func() bool, next func()) {
		deadline := time.Now().Add(10 * time.Second)
		var poll func()
		poll = func() {
			switch {
			case cond():
				fmt.Printf("OK %s\n", name)
				next()
			case time.Now().After(deadline):
				fmt.Printf("TIMEOUT %s\n", name)
				w.Terminate()
			default:
				w.After(100, poll)
			}
		}
		poll()
	}
	shows := func(text string) func() bool {
		return func() bool { return w.EvalJS("document.body ? document.body.innerText : ''") == text }
	}
	crashed := false
	w.OnCrash(func() {
		crashed = true
		w.Navigate("outlookgo://app/again")
	})
	w.Navigate("outlookgo://app/one")
	w.After(100, func() {
		until("loaded", shows("page one"), func() {
			go w.RunJS("document.body.innerText = 'changed'") // from another thread
			until("script ran", shows("changed"), func() {
				w.EvalJS("sessionStorage.setItem('view', 'calendar'); 'saved'")
				w.Unload()
				until("web process gone", func() bool { return len(webProcesses()) == 0 }, func() {
					w.Navigate("outlookgo://app/two")
					until("restored", shows("page two"), func() {
						if crashed {
							fmt.Println("UNLOAD WAS REPORTED AS A CRASH")
						}
						fmt.Printf("KEPT %s\n", w.EvalJS("String(sessionStorage.getItem('view'))"))
						for _, pid := range webProcesses() {
							_ = syscall.Kill(pid, syscall.SIGKILL)
						}
						until("recovered from a crash", func() bool { return crashed && shows("page again")() }, w.Terminate)
					})
				})
			})
		})
	})
	// Only the isolated test desktop shows the window; it must not flash up on
	// the developer's screen.
	w.Run(os.Getenv("OG_TEST_SHOW") != "")
	return 0
}

func TestWindowLifecycle(t *testing.T) {
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		t.Skip("no display available")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), childEnv+"=1", "OG_LIFECYCLE=1")
	timer := time.AfterFunc(70*time.Second, func() { _ = cmd.Process.Kill() })
	defer timer.Stop()
	raw, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("child: %v\n%s", err, raw)
	}
	if os.Getenv("OG_TEST_SHOW") != "" && !strings.Contains(string(raw), "VISIBLE true") {
		t.Error("showing the window was not reported")
	}
	for _, want := range []string{"OK loaded", "OK script ran", "OK web process gone", "OK restored", "KEPT calendar", "OK recovered from a crash"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("missing %q", want)
		}
	}
	if t.Failed() || strings.Contains(string(raw), "REPORTED AS A CRASH") {
		t.Errorf("output:\n%s", raw)
	}
}
