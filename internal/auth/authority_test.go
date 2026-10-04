package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"outlookgo/internal/config"
	"strings"
	"sync"
	"testing"
)

// mockAuthority emulates the Entra ID endpoints needed by the login flows.
type mockAuthority struct {
	srv *httptest.Server

	mu             sync.Mutex
	tokenResponses []map[string]any
	deviceResponse map[string]any
	requestLog     []url.Values
}

func newMockAuthority(t *testing.T, tenant string) *mockAuthority {
	t.Helper()
	t.Setenv("OUTLOOKGO_NO_BROWSER", "1")
	m := &mockAuthority{}
	m.deviceResponse = map[string]any{
		"device_code":      "DEVCODE",
		"user_code":        "ABCD-EFGH",
		"verification_uri": "https://microsoft.com/devicelogin",
		"message":          "Sign in",
		"expires_in":       60,
		"interval":         1,
	}
	prefix := "/" + tenant + "/oauth2/v2.0"
	m.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, prefix) {
			http.NotFound(w, r)
			return
		}
		_ = r.ParseForm()
		m.mu.Lock()
		m.requestLog = append(m.requestLog, r.PostForm)
		m.mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		switch strings.TrimPrefix(r.URL.Path, prefix) {
		case "/devicecode":
			_ = json.NewEncoder(w).Encode(m.deviceResponse)
		case "/token":
			m.mu.Lock()
			defer m.mu.Unlock()
			if len(m.tokenResponses) == 0 {
				http.Error(w, "no more responses queued", http.StatusInternalServerError)
				return
			}
			resp := m.tokenResponses[0]
			m.tokenResponses = m.tokenResponses[1:]
			_ = json.NewEncoder(w).Encode(resp)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(m.srv.Close)
	return m
}

func (m *mockAuthority) queueToken(responses ...map[string]any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tokenResponses = append(m.tokenResponses, responses...)
}

func (m *mockAuthority) lastRequest() url.Values {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.requestLog) == 0 {
		return nil
	}
	return m.requestLog[len(m.requestLog)-1]
}

func (m *mockAuthority) requests() []url.Values {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]url.Values(nil), m.requestLog...)
}

func successToken() map[string]any {
	return map[string]any{
		"access_token":  "ACCESS-TOKEN",
		"refresh_token": "REFRESH-TOKEN",
		"token_type":    "Bearer",
		"scope":         "Mail.ReadWrite",
		"expires_in":    3600,
	}
}

func testAccount(cloud string) config.Account {
	return config.Account{Email: "user@example.com", Protocol: config.ProtocolGraph, Tenant: "common", Cloud: cloud, ClientID: "test-client"}
}
