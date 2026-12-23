package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/q168/CloudGate/cloudgate-server/internal/store"
)

type AdminAPI struct{ Accounts *store.AccountStore }
type actorContextKey struct{}

func (api AdminAPI) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /admin/me", api.requireAdmin(http.HandlerFunc(api.me)))
	mux.Handle("GET /admin/accounts", api.requireAdmin(http.HandlerFunc(api.listAccounts)))
	mux.Handle("POST /admin/accounts/{id}/password", api.requireAdmin(http.HandlerFunc(api.setPassword)))
	mux.Handle("PUT /admin/accounts/{id}/quota", api.requireAdmin(http.HandlerFunc(api.setQuota)))
	mux.Handle("PUT /admin/accounts/{id}/role", api.requireAdmin(http.HandlerFunc(api.setRole)))
	mux.Handle("GET /admin/accounts/{id}/password", api.requireAdmin(http.HandlerFunc(api.revealPassword)))
	mux.Handle("GET /admin/audit", api.requireAdmin(http.HandlerFunc(api.listAudit)))
	mux.Handle("GET /admin/closures", api.requireAdmin(http.HandlerFunc(api.listClosures)))
	mux.Handle("POST /admin/closures/{id}/approve", api.requireAdmin(http.HandlerFunc(api.approveClosure)))
	mux.Handle("POST /admin/closures/{id}/reject", api.requireAdmin(http.HandlerFunc(api.rejectClosure)))
	return mux
}

func (api AdminAPI) requireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if api.Accounts == nil {
			http.Error(w, "service unavailable", http.StatusServiceUnavailable)
			return
		}
		header := r.Header.Get("Authorization")
		if !strings.HasPrefix(header, "Bearer ") {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		token := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
		actor, err := api.Accounts.AuthenticateSession(r.Context(), token)
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if actor.ForcePasswordChange {
			http.Error(w, "password change required", http.StatusForbidden)
			return
		}
		role, err := api.Accounts.Role(r.Context(), actor.ID)
		if err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if role != "admin" && role != "superadmin" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		ctx := context.WithValue(r.Context(), actorContextKey{}, actor.ID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func pageValue(raw string, fallback, max int) (int, error) {
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 0 || value > max {
		return 0, errors.New("invalid pagination")
	}
	return value, nil
}

func (api AdminAPI) me(w http.ResponseWriter, r *http.Request) {
	actor, _ := r.Context().Value(actorContextKey{}).(string)
	if actor == "" {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	role, err := api.Accounts.Role(r.Context(), actor)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"account_id": actor, "role": role})
}

func (api AdminAPI) listAccounts(w http.ResponseWriter, r *http.Request) {
	limit, err := pageValue(r.URL.Query().Get("limit"), 50, 200)
	if err != nil || limit == 0 {
		http.Error(w, "invalid limit", http.StatusBadRequest)
		return
	}
	offset, err := pageValue(r.URL.Query().Get("offset"), 0, 1000000)
	if err != nil {
		http.Error(w, "invalid offset", http.StatusBadRequest)
		return
	}
	items, err := api.Accounts.ListAccounts(r.Context(), limit, offset)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"accounts": items})
}

func (api AdminAPI) setPassword(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Password    string `json:"password"`
		ForceChange bool   `json:"force_change"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	actor, _ := r.Context().Value(actorContextKey{}).(string)
	if actor == "" {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if err := api.Accounts.SetAccountPassword(r.Context(), actor, r.PathValue("id"), request.Password, request.ForceChange); err != nil {
		if errors.Is(err, store.ErrAccountNotFound) {
			http.Error(w, "account not found", http.StatusNotFound)
			return
		}
		http.Error(w, "invalid password or operation", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (api AdminAPI) setQuota(w http.ResponseWriter, r *http.Request) {
	var request struct {
		QuotaBytes int64 `json:"quota_bytes"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	actor, _ := r.Context().Value(actorContextKey{}).(string)
	if actor == "" {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if err := api.Accounts.SetAccountQuota(r.Context(), actor, r.PathValue("id"), request.QuotaBytes); err != nil {
		switch {
		case errors.Is(err, store.ErrAccountNotFound):
			http.Error(w, "account not found", http.StatusNotFound)
		case errors.Is(err, store.ErrInvalidQuota):
			http.Error(w, "invalid quota", http.StatusBadRequest)
		case errors.Is(err, store.ErrAdminRequired):
			http.Error(w, "forbidden", http.StatusForbidden)
		default:
			http.Error(w, "internal error", http.StatusInternalServerError)
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (api AdminAPI) setRole(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Role string `json:"role"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	actor, _ := r.Context().Value(actorContextKey{}).(string)
	if actor == "" {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if err := api.Accounts.GrantRole(r.Context(), actor, r.PathValue("id"), request.Role); err != nil {
		switch {
		case errors.Is(err, store.ErrAccountNotFound):
			http.Error(w, "account not found", http.StatusNotFound)
		case errors.Is(err, store.ErrSuperadminRequired):
			http.Error(w, "superadmin required", http.StatusForbidden)
		case errors.Is(err, store.ErrInvalidRole):
			http.Error(w, "invalid role", http.StatusBadRequest)
		case errors.Is(err, store.ErrLastSuperadmin):
			http.Error(w, "cannot demote the last active superadmin", http.StatusConflict)
		default:
			http.Error(w, "internal error", http.StatusInternalServerError)
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (api AdminAPI) revealPassword(w http.ResponseWriter, r *http.Request) {
	actor, _ := r.Context().Value(actorContextKey{}).(string)
	password, err := api.Accounts.RevealAccountPassword(r.Context(), actor, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, store.ErrAccountNotFound) {
			http.Error(w, "account not found", http.StatusNotFound)
			return
		}
		if errors.Is(err, store.ErrSuperadminRequired) {
			http.Error(w, "superadmin required", http.StatusForbidden)
			return
		}
		http.Error(w, "password unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"password": password})
}

func (api AdminAPI) listAudit(w http.ResponseWriter, r *http.Request) {
	limit, err := pageValue(r.URL.Query().Get("limit"), 50, 200)
	if err != nil || limit == 0 {
		http.Error(w, "invalid limit", http.StatusBadRequest)
		return
	}
	offset, err := pageValue(r.URL.Query().Get("offset"), 0, 1000000)
	if err != nil {
		http.Error(w, "invalid offset", http.StatusBadRequest)
		return
	}
	items, err := api.Accounts.ListAudit(r.Context(), limit, offset)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": items})
}

func (api AdminAPI) listClosures(w http.ResponseWriter, r *http.Request) {
	items, err := api.Accounts.ListClosureRequests(r.Context(), 200, 0)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"requests": items})
}
func (api AdminAPI) approveClosure(w http.ResponseWriter, r *http.Request) {
	api.reviewClosure(w, r, true)
}
func (api AdminAPI) rejectClosure(w http.ResponseWriter, r *http.Request) {
	api.reviewClosure(w, r, false)
}
func (api AdminAPI) reviewClosure(w http.ResponseWriter, r *http.Request, approve bool) {
	actor, _ := r.Context().Value(actorContextKey{}).(string)
	if err := api.Accounts.ReviewAccountClosure(r.Context(), actor, r.PathValue("id"), approve); err != nil {
		if errors.Is(err, store.ErrAccountNotFound) {
			http.Error(w, "request not found", http.StatusNotFound)
			return
		}
		http.Error(w, "review unavailable", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
