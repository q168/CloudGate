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
	"strings"
	"time"
)

const (
	backendOrigin = "http://127.0.0.1:9080"
	maxInputBytes = 8 << 10
	maxOutputBytes = 1 << 20
)

type Bridge struct {
	client *http.Client
	origin string
}

func New() *Bridge {
	transport := &http.Transport{
		Proxy: nil,
		DialContext: (&net.Dialer{Timeout: 3 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		MaxIdleConns: 4,
		IdleConnTimeout: 30 * time.Second,
		TLSHandshakeTimeout: 3 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
	}
	return &Bridge{
		origin: backendOrigin,
		client: &http.Client{
			Transport: transport,
			Timeout: 15 * time.Second,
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
		"login":    {"phone": "string", "password": "string"},
		"logout":   {"token": "string"},
		"accounts": {"token": "string", "limit": 32, "offset": 32},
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
		if args.Phone == "" || len(args.Phone) > 32 || args.Password == "" || len(args.Password) > 1024 {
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
	case "accounts":
		var args accountsArgs
		if err := decodeInput(input, &args); err != nil {
			return nil, err
		}
		if !validToken(args.Token) || args.Limit < 1 || args.Limit > 200 || args.Offset < 0 || args.Offset > 1000000 {
			return nil, errors.New("invalid account query")
		}
		path := "/admin/accounts?limit=" + strconv.Itoa(args.Limit) + "&offset=" + strconv.Itoa(args.Offset)
		return b.request(ctx, http.MethodGet, path, args.Token, nil)
	default:
		return nil, errors.New("method not allowed")
	}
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
