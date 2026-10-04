package main

import (
	"strings"
	"testing"
)

func TestIMAPAttachmentsJSONAndPermanentDelete(t *testing.T) {
	testEnv(t)
	startCLIIMAP(t)

	out, err := captureStdout(t, func() error { return cmdAttachments([]string{"1", "--json"}) })
	if err != nil || !strings.Contains(out, "note.txt") {
		t.Fatalf("json attachments out=%q err=%v", out, err)
	}

	if _, err := captureStdout(t, func() error { return cmdDelete([]string{"1", "--permanent"}) }); err != nil {
		t.Fatal(err)
	}
	out, _ = captureStdout(t, func() error { return cmdList(nil) })
	if strings.Contains(out, "CLI IMAP test") {
		t.Errorf("message still present: %q", out)
	}
}
