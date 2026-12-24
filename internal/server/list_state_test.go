package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"outlookgo/internal/config"
	"outlookgo/internal/testutil"
)

// listServer answers list requests with fn and accepts everything else.
func listServer(t *testing.T, list http.HandlerFunc) (*config.Account, http.Handler) {
	t.Helper()
	testConfigDir(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/messages") {
			list(w, r)
			return
		}
		fmt.Fprint(w, `{"value":[]}`)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("OUTLOOKGO_GRAPH_BASE", srv.URL+"/v1.0")
	acct := graphAccount()
	seedToken(t, acct)
	return &acct, testHandler(newTestServer(t, acct))
}

// The page has to tell an expired sign-in from a missing connection.
func TestStoredListTellsWhyItIsShown(t *testing.T) {
	var refuse atomic.Bool
	acct, h := listServer(t, func(w http.ResponseWriter, _ *http.Request) {
		if refuse.Load() {
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `{"error":{"code":"ErrorAccessDenied","message":"mailbox is blocked"}}`)
			return
		}
		fmt.Fprint(w, `{"value":[{"id":"m1","subject":"s"}]}`)
	})
	path := "/api/mail/messages?folder=inbox&account=" + acct.Email
	if _, body := doJSON(t, h, "GET", path, nil); body["error"] != nil {
		t.Fatalf("first load: %v", body)
	}
	refuse.Store(true)
	code, body := doJSON(t, h, "GET", path+"&refresh=1", nil)
	if code != 200 || body["stale"] != true || !strings.Contains(fmt.Sprint(body["error"]), "mailbox is blocked") {
		t.Errorf("code = %d, stale = %v, error = %v; want the stored list and the reason", code, body["stale"], body["error"])
	}
}

// A list that was requested before a message was deleted still contains it.
func TestListFromBeforeAnActionIsNotStored(t *testing.T) {
	answer := make(chan struct{})
	var requests atomic.Int32
	acct, h := listServer(t, func(w http.ResponseWriter, _ *http.Request) {
		if requests.Add(1) == 1 {
			<-answer
			fmt.Fprint(w, `{"value":[{"id":"m1"},{"id":"m2"}]}`)
			return
		}
		fmt.Fprint(w, `{"value":[{"id":"m2"}]}`)
	})
	path := "/api/mail/messages?folder=inbox&account=" + acct.Email
	done := make(chan struct{})
	go func() {
		defer close(done)
		doRaw(t, h, "GET", path)
	}()
	testutil.WaitFor(t, 5*time.Second, "the first list request", func() bool { return requests.Load() == 1 })
	code, body := doJSON(t, h, "POST", "/api/mail/action",
		map[string]any{"account": acct.Email, "folder": "inbox", "ids": []string{"m1"}, "action": "delete"})
	if code != 200 {
		t.Fatalf("delete: %d %v", code, body)
	}
	close(answer)
	<-done
	_, body = doJSON(t, h, "GET", path, nil)
	if n := len(body["messages"].([]any)); n != 1 {
		t.Errorf("%d messages, want 1: the outdated list was stored", n)
	}
}
