package server

import (
	"fmt"
	"testing"

	"outlookgo/internal/graph"
	"outlookgo/internal/imapmail"
)

// The page has to know the trash to warn before messages are deleted for good.
func TestIMAPFoldersReportTheirPurpose(t *testing.T) {
	testConfigDir(t)
	acct, _ := imapAccount(t)
	s := newTestServer(t, acct)

	code, body := doJSON(t, testHandler(s), "GET", "/api/mail/folders?account="+acct.Email, nil)
	if code != 200 {
		t.Fatalf("code=%d body=%v", code, body)
	}
	got := map[string]any{}
	for _, f := range body["folders"].([]any) {
		f := f.(map[string]any)
		got[fmt.Sprint(f["name"])] = f["wellKnownName"]
	}
	for name, want := range map[string]string{"INBOX": "inbox", "Trash": "deleteditems", "Junk": "junkemail", "Archive": "archive"} {
		if got[name] != want {
			t.Errorf("%s: wellKnownName = %v, want %s", name, got[name], want)
		}
	}
}

func TestRowsShowPeople(t *testing.T) {
	to := func(names ...string) (out []graph.Recipient) {
		for _, n := range names {
			out = append(out, graph.Recipient{EmailAddress: graph.EmailAddress{Name: n, Address: n + "@example.com"}})
		}
		return out
	}
	noName := []graph.Recipient{{EmailAddress: graph.EmailAddress{Address: "bob@example.com"}}}
	for _, tt := range []struct {
		name string
		got  messageSummary
		want messageSummary
	}{
		{"one recipient", graphSummary(graph.Message{ToRecipients: to("Ann")}), messageSummary{To: "Ann"}},
		{"address only", graphSummary(graph.Message{ToRecipients: noName}), messageSummary{To: "bob@example.com"}},
		{"many recipients", graphSummary(graph.Message{ToRecipients: to("Ann", "Bob", "Cid", "Dan", "Eve")}), messageSummary{To: "Ann, Bob, Cid +2"}},
		{"IMAP", imapSummary(imapmail.MessageSummary{FromName: "Carol", FromAddress: "carol@example.com", To: []string{"Ann", "Bob"}}),
			messageSummary{FromName: "Carol", From: "carol@example.com", To: "Ann, Bob"}},
	} {
		if tt.got.To != tt.want.To || tt.got.From != tt.want.From || tt.got.FromName != tt.want.FromName {
			t.Errorf("%s: got %+v, want %+v", tt.name, tt.got, tt.want)
		}
	}
}
