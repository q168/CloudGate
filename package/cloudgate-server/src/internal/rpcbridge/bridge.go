package rpcbridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"time"
	"unicode/utf8"
)

const (
	backendOrigin  = "http://127.0.0.1:9080"
	maxInputBytes  = 8 << 10
	maxOutputBytes = 1 << 20
)

type Bridge struct {
	client *http.Client
	origin string
}

func New() *Bridge {
	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           (&net.Dialer{Timeout: 3 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		MaxIdleConns:          4,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   3 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
	}
	return &Bridge{
		origin: backendOrigin,
		client: &http.Client{
			Transport:     transport,
			Timeout:       15 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// newForTest injects a local test server. Production callers must use New.
func newForTest(origin string, client *http.Client) *Bridge {
	return &Bridge{origin: origin, client: client}
}

func List() map[string]map[string]any {
	return map[string]map[string]any{
		"login":           {"phone": "string", "password": "string"},
		"whoami":          {"token": "string"},
		"logout":          {"token": "string"},
		"accounts":        {"token": "string", "limit": 32, "offset": 32},
		"quota_set":       {"token": "string", "account_id": "string", "quota_bytes": 64},
		"password_reset":  {"token": "string", "account_id": "string", "password": "string", "force_change": true},
		"password_change": {"token": "string", "password": "string"},
		"closures":        {"token": "string"},
		"closure_review":  {"token": "string", "request_id": "string", "decision": "string"},
		"audit":           {"token": "string", "limit": 32, "offset": 32},
		"role_set":        {"token": "string", "account_id": "string", "role": "string"},
		"password_reveal": {"token": "string", "account_id": "string"},
	}
}

type loginArgs struct {
	Phone    string `json:"phone"`
	Password string `json:"password"`
}

type tokenArgs struct {
	Token string `json:"token"`
}

type accountsArgs struct {
	Token  string `json:"token"`
	Limit  int    `json:"limit"`
	Offset int    `json:"offset"`
}

type accountIDArgs struct {
	Token     string `json:"token"`
	AccountID string `json:"account_id"`
}
type quotaArgs struct {
	Token      string `json:"token"`
	AccountID  string `json:"account_id"`
	QuotaBytes int64  `json:"quota_bytes"`
}
type passwordResetArgs struct {
	Token       string `json:"token"`
	AccountID   string `json:"account_id"`
	Password    string `json:"password"`
	ForceChange bool   `json:"force_change"`
}

type passwordChangeArgs struct {
	Token    string `json:"token"`
	Password string `json:"password"`
}
type closureReviewArgs struct {
	Token     string `json:"token"`
	RequestID string `json:"request_id"`
	Decision  string `json:"decision"`
}
type roleArgs struct {
	Token     string `json:"token"`
	AccountID string `json:"account_id"`
	Role      string `json:"role"`
}

func decodeInput(r io.Reader, dst any) error {
	data, err := io.ReadAll(io.LimitReader(r, maxInputBytes+1))
	if err != nil {
		return err
	}
	if len(data) > maxInputBytes {
		return errors.New("input too large")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return errors.New("invalid input")
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return errors.New("invalid input")
	}
	return nil
}

func (b *Bridge) Call(ctx context.Context, method string, input io.Reader) (json.RawMessage, error) {
	switch method {
	case "login":
		var args loginArgs
		if err := decodeInput(input, &args); err != nil {
			return nil, err
		}
		if args.Phone == "" || len(args.Phone) > 32 || !validPassword(args.Password) {
			return nil, errors.New("invalid credentials input")
		}
		return b.request(ctx, http.MethodPost, "/auth/login", "", args)
	case "logout":
		var args tokenArgs
		if err := decodeInput(input, &args); err != nil {
			return nil, err
		}
		if !validToken(args.Token) {
			return nil, errors.New("invalid session token")
		}
		return b.request(ctx, http.MethodPost, "/auth/logout", args.Token, nil)
	case "accounts", "audit":
		var args accountsArgs
		if err := decodeInput(input, &args); err != nil {
			return nil, err
		}
		if !validToken(args.Token) || args.Limit < 1 || args.Limit > 200 || args.Offset < 0 || args.Offset > 1000000 {
			return nil, errors.New("invalid paginated query")
		}
		route := "/admin/accounts"
		if method == "audit" {
			route = "/admin/audit"
		}
		path := route + "?limit=" + strconv.Itoa(args.Limit) + "&offset=" + strconv.Itoa(args.Offset)
		return b.request(ctx, http.MethodGet, path, args.Token, nil)
	case "quota_set":
		var args quotaArgs
		if err := decodeInput(input, &args); err != nil {
			return nil, err
		}
		if !validToken(args.Token) || !validID(args.AccountID) || args.QuotaBytes < 0 {
			return nil, errors.New("invalid quota request")
		}
		return b.request(ctx, http.MethodPut, "/admin/accounts/"+args.AccountID+"/quota", args.Token, map[string]int64{"quota_bytes": args.QuotaBytes})
	case "password_change":
		var args passwordChangeArgs
		if err := decodeInput(input, &args); err != nil {
			return nil, err
		}
		if !validToken(args.Token) || !validPassword(args.Password) {
			return nil, errors.New("invalid password change request")
		}
		return b.request(ctx, http.MethodPost, "/auth/password", args.Token, map[string]string{"password": args.Password})
	case "password_reset":
		var args passwordResetArgs
		if err := decodeInput(input, &args); err != nil {
			return nil, err
		}
		if !validToken(args.Token) || !validID(args.AccountID) || !validPassword(args.Password) {
			return nil, errors.New("invalid password reset request")
		}
		return b.request(ctx, http.MethodPost, "/admin/accounts/"+args.AccountID+"/password", args.Token, map[string]any{"password": args.Password, "force_change": args.ForceChange})
	case "whoami":
		var args tokenArgs
		if err := decodeInput(input, &args); err != nil {
			return nil, err
		}
		if !validToken(args.Token) {
			return nil, errors.New("invalid session token")
		}
		return b.request(ctx, http.MethodGet, "/admin/me", args.Token, nil)
	case "closures":
		var args tokenArgs
		if err := decodeInput(input, &args); err != nil {
			return nil, err
		}
		if !validToken(args.Token) {
			return nil, errors.New("invalid session token")
		}
		return b.request(ctx, http.MethodGet, "/admin/closures", args.Token, nil)
	case "closure_review":
		var args closureReviewArgs
		if err := decodeInput(input, &args); err != nil {
			return nil, err
		}
		if !validToken(args.Token) || !validID(args.RequestID) || (args.Decision != "approve" && args.Decision != "reject") {
			return nil, errors.New("invalid closure review request")
		}
		return b.request(ctx, http.MethodPost, "/admin/closures/"+args.RequestID+"/"+args.Decision, args.Token, nil)
	case "role_set":
		var args roleArgs
		if err := decodeInput(input, &args); err != nil {
			return nil, err
		}
		if !validToken(args.Token) || !validID(args.AccountID) || (args.Role != "user" && args.Role != "admin" && args.Role != "superadmin") {
			return nil, errors.New("invalid role request")
		}
		return b.request(ctx, http.MethodPut, "/admin/accounts/"+args.AccountID+"/role", args.Token, map[string]string{"role": args.Role})
	case "password_reveal":
		var args accountIDArgs
		if err := decodeInput(input, &args); err != nil {
			return nil, err
		}
		if !validToken(args.Token) || !validID(args.AccountID) {
			return nil, errors.New("invalid password reveal request")
		}
		return b.request(ctx, http.MethodGet, "/admin/accounts/"+args.AccountID+"/password", args.Token, nil)
	default:
		return nil, errors.New("method not allowed")
	}
}

func validPassword(password string) bool {
	return utf8.ValidString(password) && len(password) >= 12 && len(password) <= 128
}

func validID(id string) bool {
	if len(id) != 36 {
		return false
	}
	for i, ch := range id {
		switch i {
		case 8, 13, 18, 23:
			if ch != '-' {
				return false
			}
		default:
			if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
				return false
			}
		}
	}
	return true
}

func validToken(token string) bool {
	if token == "" || len(token) > 512 {
		return false
	}
	for _, ch := range token {
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') ||
			(ch >= '0' && ch <= '9') || ch == '-' || ch == '_') {
			return false
		}
	}
	return true
}

func (b *Bridge) request(ctx context.Context, method, path, token string, payload any) (json.RawMessage, error) {
	if b == nil || b.client == nil || b.origin == "" {
		return nil, errors.New("bridge unavailable")
	}
	// path is selected only by the fixed method switch above; no caller URL is accepted.
	u, err := url.Parse(b.origin + path)
	if err != nil || u.Host != "127.0.0.1:9080" && b.origin == backendOrigin {
		return nil, errors.New("invalid backend endpoint")
	}
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return nil, errors.New("invalid request")
		}
		body = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, errors.New("request unavailable")
	}
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := b.client.Do(req)
	if err != nil {
		return nil, errors.New("backend unavailable")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxOutputBytes+1))
	if err != nil || len(data) > maxOutputBytes {
		return nil, errors.New("invalid backend response")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Do not parse or forward backend error bodies; they may contain diagnostics.
		result, _ := json.Marshal(map[string]any{"error": "backend request rejected", "status": resp.StatusCode})
		return result, nil
	}
	if len(data) == 0 {
		return json.RawMessage(`{}`), nil
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(data, &object); err != nil || object == nil {
		return nil, errors.New("invalid backend response")
	}
	return json.RawMessage(data), nil
}

func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 1 && args[0] == "list" {
		_ = json.NewEncoder(stdout).Encode(List())
		return 0
	}
	if len(args) != 2 || args[0] != "call" {
		fmt.Fprintln(stderr, "invalid rpcd invocation")
		return 2
	}
	result, err := New().Call(context.Background(), args[1], stdin)
	if err != nil {
		// Never include request data, tokens, passwords, or backend response bodies.
		_ = json.NewEncoder(stdout).Encode(map[string]string{"error": "invalid or unavailable request"})
		return 0
	}
	_, _ = stdout.Write(append(result, '\n'))
	return 0
}

func Main() {
	os.Exit(Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
