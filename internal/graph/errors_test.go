package graph

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestDoDecodeError(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, "<html>not json</html>")
	})
	if _, err := c.Me(context.Background()); err == nil {
		t.Fatal("expected decode error")
	}
}

func TestGetMessageNotFound(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		io.WriteString(w, `{"error":{"code":"ErrorItemNotFound","message":"The specified object was not found."}}`)
	})
	_, err := c.GetMessage(context.Background(), "missing")
	if err == nil || !strings.Contains(err.Error(), "ErrorItemNotFound") {
		t.Fatalf("err = %v", err)
	}
}

func TestMoveMessageServerError(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		io.WriteString(w, `{"error":{"code":"ErrorInternalServerError","message":"boom"}}`)
	})
	if _, err := c.MoveMessage(context.Background(), "m1", "archive"); err == nil {
		t.Fatal("expected error")
	}
}

func TestListFoldersChildErrorIsTolerated(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/childFolders") {
			w.WriteHeader(http.StatusInternalServerError)
			io.WriteString(w, `{"error":{"code":"ErrorInternalServerError","message":"child failure"}}`)
			return
		}
		io.WriteString(w, `{"value":[{"id":"f1","displayName":"Inbox","childFolderCount":1}]}`)
	})
	folders, err := c.ListFolders(context.Background())
	if err != nil {
		t.Fatalf("child folder failure should not fail listing: %v", err)
	}
	if len(folders) != 1 || folders[0].DisplayName != "Inbox" {
		t.Fatalf("folders = %+v", folders)
	}
}

func TestSearchMessagesDefaultTop(t *testing.T) {
	var query string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		io.WriteString(w, `{"value":[]}`)
	})
	if _, err := c.SearchMessages(context.Background(), "anything", 0); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(query, "%24top=25") {
		t.Errorf("query = %q", query)
	}
}

func TestDoMarshalError(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {})
	// A channel cannot be marshalled to JSON.
	err := c.do(context.Background(), http.MethodPost, "/me/sendMail", make(chan int), nil)
	if err == nil {
		t.Fatal("expected marshal error")
	}
}

func TestListAttachmentsError(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		io.WriteString(w, `{"error":{"code":"ErrorAccessDenied","message":"no"}}`)
	})
	if _, err := c.ListAttachments(context.Background(), "m1"); err == nil {
		t.Fatal("expected error")
	}
}

func TestDownloadAttachmentWriteError(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "data")
	})
	if err := c.DownloadAttachment(context.Background(), "m", "a", errWriter{}); err == nil {
		t.Fatal("expected write error")
	}
}

type errWriter struct{}

func (errWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
