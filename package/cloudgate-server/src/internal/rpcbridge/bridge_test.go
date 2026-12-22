package rpcbridge

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestListAdvertisesOnlyImplementedMethods(t *testing.T) {
	methods := List()
	if len(methods) != 3 {
		t.Fatalf("expected 3 methods, got %d", len(methods))
	}
	if _, ok := methods["login"]; !ok {
		t.Fatal("login method missing")
	}
	if _, ok := methods["accounts"]; !ok {
		t.Fatal("accounts method missing")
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
