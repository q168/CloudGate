package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/q168/CloudGate/cloudgate-server/internal/store"
)

type AuthAPI struct { Accounts *store.AccountStore }

func (api AuthAPI) Handler() http.Handler {
	mux:=http.NewServeMux()
	mux.HandleFunc("POST /auth/login",api.login)
	mux.HandleFunc("POST /auth/logout",api.logout)
	return mux
}

func (api AuthAPI) login(w http.ResponseWriter,r *http.Request) {
	if api.Accounts==nil { http.Error(w,"service unavailable",http.StatusServiceUnavailable); return }
	var request struct { Phone string `json:"phone"`; Password string `json:"password"` }
	r.Body=http.MaxBytesReader(w,r.Body,4096)
	decoder:=json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err:=decoder.Decode(&request);err!=nil { http.Error(w,"invalid request",http.StatusBadRequest); return }
	if err:=decoder.Decode(&struct{}{});err!=io.EOF { http.Error(w,"invalid request",http.StatusBadRequest); return }
	session,err:=api.Accounts.Login(r.Context(),request.Phone,request.Password)
	if err!=nil {
		if errors.Is(err,store.ErrAuthenticationFailed) { http.Error(w,"invalid credentials",http.StatusUnauthorized); return }
		http.Error(w,"login unavailable",http.StatusServiceUnavailable)
		return
	}
	writeJSON(w,http.StatusOK,map[string]any{"token":session.Token,"expires_at":session.ExpiresAt})
}

func (api AuthAPI) logout(w http.ResponseWriter,r *http.Request) {
	if api.Accounts==nil { http.Error(w,"service unavailable",http.StatusServiceUnavailable); return }
	header:=r.Header.Get("Authorization")
	if len(header)<8 || header[:7]!="Bearer " { http.Error(w,"unauthorized",http.StatusUnauthorized); return }
	if err:=api.Accounts.RevokeSession(r.Context(),header[7:]);err!=nil { http.Error(w,"unauthorized",http.StatusUnauthorized); return }
	writeJSON(w,http.StatusOK,map[string]bool{"ok":true})
}
