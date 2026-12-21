package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/q168/CloudGate/cloudgate-server/internal/account"
	"github.com/q168/CloudGate/cloudgate-server/internal/store"
)

type AuthAPI struct { Accounts *store.AccountStore }

func (api AuthAPI) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /auth/register", api.register)
	mux.HandleFunc("POST /auth/login", api.login)
	mux.HandleFunc("POST /auth/logout", api.logout)
	mux.HandleFunc("POST /auth/password", api.changePassword)
	mux.HandleFunc("POST /auth/closure-request", api.requestClosure)
	return mux
}

func decodeRequest(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil { http.Error(w, "invalid request", http.StatusBadRequest); return false }
	if err := decoder.Decode(&struct{}{}); err != io.EOF { http.Error(w, "invalid request", http.StatusBadRequest); return false }
	return true
}

func (api AuthAPI) register(w http.ResponseWriter, r *http.Request) {
	if api.Accounts == nil { http.Error(w, "service unavailable", http.StatusServiceUnavailable); return }
	var request struct {
		Phone string `json:"phone"`
		Password string `json:"password"`
		Consents struct {
			WiFi bool `json:"wifi_terms"`
			Storage bool `json:"storage_terms"`
			Privacy bool `json:"privacy_notice"`
		} `json:"consents"`
	}
	if !decodeRequest(w, r, &request) { return }
	if !request.Consents.WiFi || !request.Consents.Storage || !request.Consents.Privacy {
		http.Error(w, "all three independent consents are required", http.StatusBadRequest)
		return
	}
	// Consent document versions are controlled by the server, never supplied by
	// the browser, so clients cannot claim acceptance of an arbitrary version.
	grants := []store.ConsentGrant{
		{Kind: account.ConsentWiFi, Version: "1"},
		{Kind: account.ConsentStorage, Version: "1"},
		{Kind: account.ConsentPrivacy, Version: "1"},
	}
	created, err := api.Accounts.Register(r.Context(), request.Phone, request.Password, grants)
	if err != nil {
		if errors.Is(err, store.ErrPhoneRegistered) { http.Error(w, "phone number already registered", http.StatusConflict); return }
		if errors.Is(err, account.ErrInvalidPhone) || errors.Is(err, account.ErrInvalidPassword) {
			http.Error(w, "invalid phone number or password", http.StatusBadRequest); return
		}
		http.Error(w, "registration unavailable", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"account_id": created.ID, "status": created.Status})
}

func (api AuthAPI) login(w http.ResponseWriter, r *http.Request) {
	if api.Accounts == nil { http.Error(w, "service unavailable", http.StatusServiceUnavailable); return }
	var request struct { Phone string `json:"phone"`; Password string `json:"password"` }
	if !decodeRequest(w, r, &request) { return }
	session, err := api.Accounts.Login(r.Context(), request.Phone, request.Password)
	if err != nil {
		if errors.Is(err, store.ErrAuthenticationFailed) { http.Error(w, "invalid credentials", http.StatusUnauthorized); return }
		http.Error(w, "login unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": session.Token, "expires_at": session.ExpiresAt, "force_password_change": session.ForcePasswordChange})
}

func (api AuthAPI) changePassword(w http.ResponseWriter, r *http.Request) {
	if api.Accounts == nil { http.Error(w, "service unavailable", http.StatusServiceUnavailable); return }
	header := r.Header.Get("Authorization")
	if len(header) < 8 || header[:7] != "Bearer " { http.Error(w, "unauthorized", http.StatusUnauthorized); return }
	token := header[7:]
	actor, err := api.Accounts.AuthenticateSession(r.Context(), token)
	if err != nil { http.Error(w, "unauthorized", http.StatusUnauthorized); return }
	var request struct { Password string `json:"password"` }
	if !decodeRequest(w, r, &request) { return }
	if err := api.Accounts.ChangeOwnPassword(r.Context(), actor.ID, token, request.Password); err != nil {
		http.Error(w, "invalid password or session", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (api AuthAPI) requestClosure(w http.ResponseWriter, r *http.Request) {
	if api.Accounts == nil { http.Error(w, "service unavailable", http.StatusServiceUnavailable); return }
	header := r.Header.Get("Authorization")
	if len(header) < 8 || header[:7] != "Bearer " { http.Error(w, "unauthorized", http.StatusUnauthorized); return }
	token := header[7:]
	actor, err := api.Accounts.AuthenticateSession(r.Context(), token)
	if err != nil { http.Error(w, "unauthorized", http.StatusUnauthorized); return }
	if err := api.Accounts.RequestAccountClosure(r.Context(), actor.ID); err != nil {
		if errors.Is(err, store.ErrClosurePending) { http.Error(w, "closure request already pending", http.StatusConflict); return }
		if errors.Is(err, store.ErrAccountNotFound) { http.Error(w, "account not found", http.StatusNotFound); return }
		http.Error(w, "request unavailable", http.StatusInternalServerError); return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "pending", "message": "注销申请已提交，等待管理员审核；账号和数据暂不删除。"})
}

func (api AuthAPI) logout(w http.ResponseWriter, r *http.Request) {
	if api.Accounts == nil { http.Error(w, "service unavailable", http.StatusServiceUnavailable); return }
	header := r.Header.Get("Authorization")
	if len(header) < 8 || header[:7] != "Bearer " { http.Error(w, "unauthorized", http.StatusUnauthorized); return }
	if err := api.Accounts.RevokeSession(r.Context(), header[7:]); err != nil { http.Error(w, "unauthorized", http.StatusUnauthorized); return }
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
