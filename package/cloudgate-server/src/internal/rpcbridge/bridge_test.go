package rpcbridge

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestListAdvertisesOnlyImplementedMethods(t *testing.T) {
	methods := List()
	if len(methods) != 12 {
		t.Fatalf("expected 12 methods, got %d", len(methods))
	}
	if _, ok := methods["login"]; !ok {
		t.Fatal("login method missing")
	}
	for _, name := range []string{"login", "logout", "whoami", "accounts", "quota_set", "password_reset", "password_change", "closures", "closure_review", "audit", "role_set", "password_reveal"} {
		if _, ok := methods[name]; !ok {
			t.Errorf("%s method missing", name)
		}
	}
}

func TestRejectUnknownMethod(t *testing.T) {
	_, err := newForTest("http://127.0.0.1:1", http.DefaultClient).Call(context.Background(), "proxy", strings.NewReader(`{}`))
	if err == nil {
		t.Fatal("unknown method was accepted")
	}
}

func TestRejectInvalidBearerTokenCharacters(t *testing.T) {
	if validToken("valid_token-123") != true {
		t.Fatal("URL-safe token rejected")
	}
	for _, token := range []string{"has space", "has\\ttab", "has/slash", "has+plus", "has\\nnewline"} {
		if validToken(token) {
			t.Fatalf("accepted invalid token %q", token)
		}
	}
}

func TestPasswordValidationMatchesBackendByteBounds(t *testing.T) {
	if !validPassword("123456789012") {
		t.Fatal("12-byte password rejected")
	}
	for _, password := range []string{"short", strings.Repeat("x", 129)} {
		if validPassword(password) {
			t.Fatalf("accepted password with %d bytes", len(password))
		}
	}
}

func TestRejectMalformedUnknownAndOversizedInput(t *testing.T) {
	bridge := newForTest("http://127.0.0.1:1", http.DefaultClient)
	cases := []string{
		`{"phone":"0912345678","password":"x","url":"http://example.com"}`,
		`{"phone":`,
		strings.Repeat("x", maxInputBytes+1),
	}
	for _, input := range cases {
		if _, err := bridge.Call(context.Background(), "login", strings.NewReader(input)); err == nil {
			t.Fatalf("accepted invalid input of length %d", len(input))
		}
	}
}

func TestLoginForwardsCredentialsOnlyToFixedRoute(t *testing.T) {
	var gotPath, gotMethod, gotContentType string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotMethod, gotContentType = r.URL.RequestURI(), r.Method, r.Header.Get("Content-Type")
		body, _ := io.ReadAll(r.Body)
		if string(body) != `{"phone":"0912345678","password":"test-password"}` {
			t.Errorf("unexpected login body")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"token":"test-token","force_password_change":false}`)
	}))
	defer server.Close()
	bridge := newForTest(server.URL, server.Client())
	result, err := bridge.Call(context.Background(), "login", strings.NewReader(`{"phone":"0912345678","password":"test-password"}`))
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/auth/login" || gotMethod != http.MethodPost || gotContentType != "application/json" {
		t.Fatalf("unexpected backend request: %s %s %s", gotMethod, gotPath, gotContentType)
	}
	if !strings.Contains(string(result), "test-token") {
		t.Fatal("login response token missing")
	}
}

func TestAccountsForwardsBearerAndBoundsPagination(t *testing.T) {
	var gotAuth, gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotPath = r.Header.Get("Authorization"), r.URL.RequestURI()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"accounts":[]}`)
	}))
	defer server.Close()
	bridge := newForTest(server.URL, server.Client())
	_, err := bridge.Call(context.Background(), "accounts", strings.NewReader(`{"token":"session-token","limit":20,"offset":40}`))
	if err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer session-token" || gotPath != "/admin/accounts?limit=20&offset=40" {
		t.Fatalf("unexpected auth or path: %q %q", gotAuth, gotPath)
	}
	if _, err := bridge.Call(context.Background(), "accounts", strings.NewReader(`{"token":"session-token","limit":201,"offset":0}`)); err == nil {
		t.Fatal("out-of-range pagination was accepted")
	}
}

func TestBackendErrorBodyIsNotForwarded(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "sensitive diagnostic", http.StatusUnauthorized)
	}))
	defer server.Close()
	bridge := newForTest(server.URL, server.Client())
	result, err := bridge.Call(context.Background(), "logout", strings.NewReader(`{"token":"session-token"}`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(result), "sensitive diagnostic") || !strings.Contains(string(result), "401") {
		t.Fatalf("unexpected error response: %s", result)
	}
}

func TestAdminMethodsUseOnlyFixedRoutes(t *testing.T) {
	const id = "123e4567-e89b-12d3-a456-426614174000"
	cases := []struct {
		method, input, httpMethod, path string
	}{
		{"whoami", `{"token":"session-token"}`, http.MethodGet, "/admin/me"},
		{"quota_set", `{"token":"session-token","account_id":"` + id + `","quota_bytes":1048576}`, http.MethodPut, "/admin/accounts/" + id + "/quota"},
		{"password_reset", `{"token":"session-token","account_id":"` + id + `","password":"new-password-123","force_change":true}`, http.MethodPost, "/admin/accounts/" + id + "/password"},
		{"password_change", `{"token":"session-token","password":"new-password-123"}`, http.MethodPost, "/auth/password"},
		{"closures", `{"token":"session-token"}`, http.MethodGet, "/admin/closures"},
		{"closure_review", `{"token":"session-token","request_id":"` + id + `","decision":"approve"}`, http.MethodPost, "/admin/closures/" + id + "/approve"},
		{"audit", `{"token":"session-token","limit":10,"offset":0}`, http.MethodGet, "/admin/audit?limit=10&offset=0"},
		{"role_set", `{"token":"session-token","account_id":"` + id + `","role":"admin"}`, http.MethodPut, "/admin/accounts/" + id + "/role"},
		{"role_set_revoke", `{"token":"session-token","account_id":"` + id + `","role":"user"}`, http.MethodPut, "/admin/accounts/" + id + "/role"},
		{"password_reveal", `{"token":"session-token","account_id":"` + id + `"}`, http.MethodGet, "/admin/accounts/" + id + "/password"},
	}
	for _, tc := range cases {
		t.Run(tc.method, func(t *testing.T) {
			var gotMethod, gotPath, gotAuth string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotAuth = r.Method, r.URL.RequestURI(), r.Header.Get("Authorization")
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"ok":true}`)
			}))
			defer server.Close()
			bridge := newForTest(server.URL, server.Client())
			if _, err := bridge.Call(context.Background(), tc.method, strings.NewReader(tc.input)); err != nil {
				t.Fatal(err)
			}
			if gotMethod != tc.httpMethod || gotPath != tc.path || gotAuth != "Bearer session-token" {
				t.Fatalf("unexpected backend request: %s %s auth=%q", gotMethod, gotPath, gotAuth)
			}
		})
	}
}

func TestRejectInvalidIDsAndAdminArguments(t *testing.T) {
	bridge := newForTest("http://127.0.0.1:1", http.DefaultClient)
	cases := []struct{ method, input string }{
		{"quota_set", `{"token":"session-token","account_id":"../../etc/passwd","quota_bytes":1}`},
		{"quota_set", `{"token":"session-token","account_id":"123e4567-e89b-12d3-a456-426614174000","quota_bytes":-1}`},
		{"password_reset", `{"token":"session-token","account_id":"123e4567-e89b-12d3-a456-426614174000","password":""}`},
		{"closure_review", `{"token":"session-token","request_id":"123e4567-e89b-12d3-a456-426614174000","decision":"delete"}`},
		{"role_set", `{"token":"session-token","account_id":"123e4567-e89b-12d3-a456-426614174000","role":"owner"}`},
		{"password_reveal", `{"token":"session-token","account_id":"not-an-id"}`},
	}
	for _, tc := range cases {
		if _, err := bridge.Call(context.Background(), tc.method, strings.NewReader(tc.input)); err == nil {
			t.Errorf("%s accepted invalid input: %s", tc.method, tc.input)
		}
	}
}

func TestRunListEmitsJSONSignature(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"list"}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("list exit code=%d stderr=%s", code, stderr.String())
	}
	var methods map[string]map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &methods); err != nil {
		t.Fatalf("list did not emit JSON: %v", err)
	}
	if len(methods) != 12 {
		t.Fatalf("list returned %d methods, want 12", len(methods))
	}
}

func TestRunNeverEchoesInvalidInputSecrets(t *testing.T) {
	const secret = "do-not-print-this-password"
	var stdout, stderr bytes.Buffer
	code := Run([]string{"call", "not-a-method"}, strings.NewReader(`{"password":"`+secret+`"}`), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("call exit code=%d", code)
	}
	if strings.Contains(stdout.String(), secret) || strings.Contains(stderr.String(), secret) {
		t.Fatal("rpcd helper echoed a supplied secret")
	}
}
