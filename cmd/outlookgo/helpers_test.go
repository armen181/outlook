package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"outlookgo/internal/auth"
	"outlookgo/internal/config"
	"strings"
	"sync"
	"testing"
	"time"
)

// streamCapture captures os.Stdout without blocking the caller, so tests can
// read partial output while a command is still running.
type streamCapture struct {
	mu   sync.Mutex
	buf  bytes.Buffer
	w    *os.File
	old  *os.File
	done chan struct{}
	once sync.Once
}

func startStreamCapture(t *testing.T) *streamCapture {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	s := &streamCapture{w: w, old: old, done: make(chan struct{})}
	go func() {
		defer close(s.done)
		buf := make([]byte, 4096)
		for {
			n, err := r.Read(buf)
			if n > 0 {
				s.mu.Lock()
				s.buf.Write(buf[:n])
				s.mu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()
	t.Cleanup(func() { s.stop() })
	return s
}
func (s *streamCapture) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}
func (s *streamCapture) stop() string {
	s.once.Do(func() {
		if s.old != nil {
			os.Stdout = s.old
		}
		_ = s.w.Close()
		<-s.done
	})
	return s.String()
}

// captureAll runs fn capturing both stdout and stderr.
func captureAll(t *testing.T, fn func() error) (string, string, error) {
	t.Helper()
	oldOut, oldErr := os.Stdout, os.Stderr
	rOut, wOut, _ := os.Pipe()
	rErr, wErr, _ := os.Pipe()
	os.Stdout, os.Stderr = wOut, wErr

	var wg sync.WaitGroup
	var outBuf, errBuf bytes.Buffer
	wg.Add(2)
	go func() { defer wg.Done(); _, _ = io.Copy(&outBuf, rOut) }()
	go func() { defer wg.Done(); _, _ = io.Copy(&errBuf, rErr) }()

	err := fn()
	_ = wOut.Close()
	_ = wErr.Close()
	os.Stdout, os.Stderr = oldOut, oldErr
	wg.Wait()
	return outBuf.String(), errBuf.String(), err
}

// runCaptured executes run(args) while capturing stdout/stderr and returns the exit code.
func runCaptured(t *testing.T, args ...string) (string, string, int) {
	t.Helper()
	var code int
	out, errOut, _ := captureAll(t, func() error { code = run(args); return nil })
	return out, errOut, code
}

type cliAuthority struct {
	mu             sync.Mutex
	deviceRequests []url.Values
	tokenQueue     []map[string]any
	srv            *httptest.Server
}

func startCLIAuthority(t *testing.T) *cliAuthority {
	t.Helper()
	a := &cliAuthority{}
	a.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		a.mu.Lock()
		a.deviceRequests = append(a.deviceRequests, r.PostForm)
		a.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/devicecode"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"device_code": "DEV", "user_code": "CODE-1", "verification_uri": "https://example.com/devicelogin",
				"message": "Sign in", "expires_in": 60, "interval": 1,
			})
		case strings.HasSuffix(r.URL.Path, "/token"):
			a.mu.Lock()
			defer a.mu.Unlock()
			if len(a.tokenQueue) == 0 {
				http.Error(w, "no responses", http.StatusInternalServerError)
				return
			}
			resp := a.tokenQueue[0]
			a.tokenQueue = a.tokenQueue[1:]
			_ = json.NewEncoder(w).Encode(resp)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(a.srv.Close)
	return a
}
func (a *cliAuthority) queue(responses ...map[string]any) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.tokenQueue = append(a.tokenQueue, responses...)
}
func oauthTokenResponse() map[string]any {
	return map[string]any{
		"access_token": "CLI-ACCESS", "refresh_token": "CLI-REFRESH", "token_type": "Bearer",
		"scope": "Mail.ReadWrite", "expires_in": 3600,
	}
}
func withStdinValue[T any](t *testing.T, content string, fn func() (T, error)) (T, error) {
	t.Helper()
	old := os.Stdin
	f, err := os.CreateTemp(t.TempDir(), "stdin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(content); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	os.Stdin = f
	defer func() {
		os.Stdin = old
		f.Close()
	}()
	return fn()
}

func testEnv(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("OUTLOOKGO_CONFIG_DIR", dir)
	t.Setenv("OUTLOOKGO_NO_BROWSER", "1")
	return dir
}
func seedAccount(t *testing.T, acct config.Account) {
	t.Helper()
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.AddOrUpdate(acct)
	cfg.DefaultAccount = acct.Email
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
}
func seedToken(t *testing.T, acct config.Account) {
	t.Helper()
	tok := &auth.Token{AccessToken: "TEST-TOKEN", RefreshToken: "TEST-REFRESH", ExpiresAt: time.Now().Add(time.Hour)}
	if err := auth.SaveToken(acct.Key(), tok); err != nil {
		t.Fatal(err)
	}
}

// captureStdout runs fn while capturing everything written to os.Stdout.
func captureStdout(t *testing.T, fn func() error) (string, error) {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w

	done := make(chan string, 1)
	go func() {
		data, _ := io.ReadAll(r)
		done <- string(data)
	}()

	fnErr := fn()
	_ = w.Close()
	os.Stdout = old
	out := <-done
	_ = r.Close()
	return out, fnErr
}

// withStdin feeds content to os.Stdin for the duration of fn.
func withStdin(t *testing.T, content string, fn func() error) error {
	t.Helper()
	old := os.Stdin
	f, err := os.CreateTemp(t.TempDir(), "stdin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(content); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	os.Stdin = f
	defer func() {
		os.Stdin = old
		f.Close()
	}()
	return fn()
}
