package main

import (
	"encoding/json"
	"outlookgo/internal/config"
	"testing"
)

func TestGuessContentTypeExtended(t *testing.T) {
	cases := map[string]string{
		"a.zip": "application/zip", "b.csv": "text/csv", "c.json": "application/json",
		"d.jpg": "image/jpeg", "e.jpeg": "image/jpeg", "f.gif": "image/gif",
		"g.md": "text/plain", "h.log": "text/plain", "i.unknown": "application/octet-stream",
	}
	for path, want := range cases {
		if got := guessContentType(path); got != want {
			t.Errorf("guessContentType(%q) = %q, want %q", path, got, want)
		}
	}
}
func TestGraphSendHTMLWithBcc(t *testing.T) {
	testEnv(t)
	mock := newGraphMock(t)
	acct := config.Account{Email: "alice@example.com", Protocol: config.ProtocolGraph}
	seedAccount(t, acct)
	seedToken(t, acct)

	_, err := captureStdout(t, func() error {
		return cmdSend([]string{"--to", "bob@example.com", "--bcc", "secret@example.com", "--subject", "HTML", "--body", "<p>hi</p>", "--html"})
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, body := mock.request()
	var payload struct {
		Message struct {
			Body struct {
				ContentType string `json:"contentType"`
			} `json:"body"`
			BccRecipients []any `json:"bccRecipients"`
		} `json:"message"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Message.Body.ContentType != "html" || len(payload.Message.BccRecipients) != 1 {
		t.Errorf("payload = %s", body)
	}
}
