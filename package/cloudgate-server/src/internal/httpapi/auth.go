package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/q168/CloudGate/cloudgate-server/internal/account"
	"github.com/q168/CloudGate/cloudgate-server/internal/store"
)

type AuthAPI struct {
	Accounts *store.AccountStore
	Limiter  *rateLimiter
	KDFSlots chan struct{}
}

func (api AuthAPI) limiter() *rateLimiter {
	if api.Limiter != nil {
		return api.Limiter
	}
	return NewRateLimiter(4096)
}

// Only RemoteAddr is trusted. Forwarded headers are ignored until a trusted proxy is configured.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	if net.ParseIP(r.RemoteAddr) != nil {
		return r.RemoteAddr
	}
	return "unknown"
}
func (api AuthAPI) Handler() http.Handler {
	if api.Limiter == nil {
		api.Limiter = NewRateLimiter(4096)
	}
	if api.KDFSlots == nil {
		api.KDFSlots = make(chan struct{}, 2)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /auth/register", api.register)
	mux.HandleFunc("POST /auth/login", api.login)
	mux.HandleFunc("POST /auth/logout", api.logout)
	mux.HandleFunc("POST /auth/password", api.changePassword)
	mux.HandleFunc("POST /auth/closure-request", api.requestClosure)
	return mux
}
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any, max int64) bool {
	r.Body = http.MaxBytesReader(w, r.Body, max)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return false
	}
	if err := d.Decode(&struct{}{}); err != io.EOF {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return false
	}
	return true
}
func rateLimited(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "60")
	http.Error(w, "too many requests", http.StatusTooManyRequests)
}
func (api AuthAPI) acquireKDF(w http.ResponseWriter) bool {
	select {
	case api.KDFSlots <- struct{}{}:
		return true
	default:
		w.Header().Set("Retry-After", "1")
		http.Error(w, "authentication service busy", http.StatusServiceUnavailable)
		return false
	}
}
func (api AuthAPI) register(w http.ResponseWriter, r *http.Request) {
	if api.Accounts == nil {
		http.Error(w, "service unavailable", http.StatusServiceUnavailable)
		return
	}
	if !api.limiter().allow("register:ip:"+clientIP(r), 5, time.Hour, time.Now()) {
		rateLimited(w)
		return
	}
	var req struct {
		Phone    string `json:"phone"`
		Password string `json:"password"`
		Consents struct {
			WiFi    bool `json:"wifi_terms"`
			Storage bool `json:"storage_terms"`
			Privacy bool `json:"privacy_notice"`
		} `json:"consents"`
	}
	if !decodeJSON(w, r, &req, 8192) {
		return
	}
	if !req.Consents.WiFi || !req.Consents.Storage || !req.Consents.Privacy {
		http.Error(w, "all three independent consents are required", http.StatusBadRequest)
		return
	}
	// The server, not the browser, chooses the active consent document versions.
	grants := []store.ConsentGrant{
		{Kind: account.ConsentWiFi, Version: "1"},
		{Kind: account.ConsentStorage, Version: "1"},
		{Kind: account.ConsentPrivacy, Version: "1"},
	}
	if !api.acquireKDF(w) {
		return
	}
	defer func() { <-api.KDFSlots }()
	created, err := api.Accounts.Register(r.Context(), req.Phone, req.Password, grants)
	if err != nil {
		if errors.Is(err, store.ErrPhoneRegistered) {
			http.Error(w, "phone already registered", http.StatusConflict)
			return
		}
		http.Error(w, "invalid registration details", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": created.ID, "phone": created.Phone, "status": created.Status})
}
func (api AuthAPI) login(w http.ResponseWriter, r *http.Request) {
	if api.Accounts == nil {
		http.Error(w, "service unavailable", http.StatusServiceUnavailable)
		return
	}
	l := api.limiter()
	ip := clientIP(r)
	if !l.allow("login:ip:"+ip, 10, 10*time.Minute, time.Now()) {
		rateLimited(w)
		return
	}
	var req struct {
		Phone    string `json:"phone"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &req, 4096) {
		return
	}
	if !l.allow("login:phone:"+req.Phone, 8, 10*time.Minute, time.Now()) {
		rateLimited(w)
		return
	}
	if !api.acquireKDF(w) {
		return
	}
	defer func() { <-api.KDFSlots }()
	session, err := api.Accounts.Login(r.Context(), req.Phone, req.Password)
	if err != nil {
		if errors.Is(err, store.ErrAuthenticationFailed) {
			http.Error(w, "invalid credentials", http.StatusUnauthorized)
			return
		}
		http.Error(w, "login unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": session.Token, "expires_at": session.ExpiresAt, "force_password_change": session.ForcePasswordChange})
}
func bearerToken(r *http.Request) (string, bool) {
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, "Bearer ") {
		return "", false
	}
	t := strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
	return t, t != ""
}
func (api AuthAPI) changePassword(w http.ResponseWriter, r *http.Request) {
	if api.Accounts == nil {
		http.Error(w, "service unavailable", http.StatusServiceUnavailable)
		return
	}
	token, ok := bearerToken(r)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	actor, err := api.Accounts.AuthenticateSession(r.Context(), token)
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &req, 4096) {
		return
	}
	if err := api.Accounts.ChangeOwnPassword(r.Context(), actor.ID, token, req.Password); err != nil {
		http.Error(w, "invalid password or session", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
func (api AuthAPI) requestClosure(w http.ResponseWriter, r *http.Request) {
	if api.Accounts == nil {
		http.Error(w, "service unavailable", http.StatusServiceUnavailable)
		return
	}
	token, ok := bearerToken(r)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	actor, err := api.Accounts.AuthenticateSession(r.Context(), token)
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if err := api.Accounts.RequestAccountClosure(r.Context(), actor.ID); err != nil {
		if errors.Is(err, store.ErrClosurePending) {
			http.Error(w, "closure request already pending", http.StatusConflict)
			return
		}
		if errors.Is(err, store.ErrAccountNotFound) {
			http.Error(w, "account not found", http.StatusNotFound)
			return
		}
		http.Error(w, "request unavailable", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "pending", "message": "注销申请已提交，等待管理员审核；账号和数据暂不删除。"})
}
func (api AuthAPI) logout(w http.ResponseWriter, r *http.Request) {
	if api.Accounts == nil {
		http.Error(w, "service unavailable", http.StatusServiceUnavailable)
		return
	}
	token, ok := bearerToken(r)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if err := api.Accounts.RevokeSession(r.Context(), token); err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
