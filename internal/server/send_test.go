package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSendWithAttachments(t *testing.T) {
	testConfigDir(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)
	f := newGraphFixture(t)
	f.mu.Lock()
	f.requests = nil
	f.mu.Unlock()

	payload, _ := json.Marshal(map[string]any{
		"account": acct.Email,
		"to":      []string{"bob@example.com"},
		"subject": "With files",
		"body":    "<p>see attached</p>",
		"html":    true,
		"attachments": []map[string]any{
			{"name": "notes.txt", "contentType": "text/plain", "dataBase64": "aGVsbG8="},
			{"name": "logo.png", "contentType": "image/png", "dataBase64": "aGk=", "inline": true, "contentId": "logo1"},
		},
	})
	req := httptest.NewRequest("POST", "/api/mail/send", bytes.NewReader(payload))
	req.Host = "127.0.0.1:8484"
	req.Header.Set("X-Auth-Token", s.SessionToken())
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("send code = %d (%s)", rec.Code, rec.Body.String())
	}

	var sent map[string]any
	for _, r := range f.requests {
		if strings.HasSuffix(r.Path, "/sendMail") {
			if err := json.Unmarshal(r.Body, &sent); err != nil {
				t.Fatal(err)
			}
		}
	}
	msg, _ := sent["message"].(map[string]any)
	atts, _ := msg["attachments"].([]any)
	if len(atts) != 2 {
		t.Fatalf("attachments = %v", msg["attachments"])
	}
	first := atts[0].(map[string]any)
	if first["name"] != "notes.txt" || first["contentBytes"] != "aGVsbG8=" {
		t.Errorf("first attachment = %v", first)
	}
	inline := atts[1].(map[string]any)
	if inline["isInline"] != true || inline["contentId"] != "logo1" {
		t.Errorf("inline attachment = %v", inline)
	}
	body, _ := msg["body"].(map[string]any)
	if body["contentType"] != "html" {
		t.Errorf("body = %v", body)
	}
}

func TestSendRejectsOversizedAttachment(t *testing.T) {
	testConfigDir(t)
	acct := graphAccount()
	seedToken(t, acct)
	s := newTestServer(t, acct)
	h := testHandler(s)
	newGraphFixture(t)

	big := base64.StdEncoding.EncodeToString(make([]byte, maxAttachmentBytes+1))
	code, _ := doJSON(t, h, "POST", "/api/mail/send", map[string]any{
		"account": acct.Email, "to": []string{"bob@example.com"}, "subject": "big", "body": "x",
		"attachments": []map[string]any{{"name": "big.bin", "dataBase64": big}},
	})
	if code != http.StatusBadRequest {
		t.Fatalf("oversized attachment code = %d", code)
	}
}
