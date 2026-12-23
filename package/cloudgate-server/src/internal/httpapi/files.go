package httpapi

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"net/url"
	"syscall"

	"github.com/q168/CloudGate/cloudgate-server/internal/account"
	"github.com/q168/CloudGate/cloudgate-server/internal/storage"
	"github.com/q168/CloudGate/cloudgate-server/internal/store"
)

// FileAPI exposes the authenticated user's own files only. Account identity is
// always taken from the verified session, never from request parameters.
type FileAPI struct {
	Accounts *store.AccountStore
	Files *storage.Store
	MaxUploadBytes int64
}

func (api FileAPI) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /files", api.list)
	mux.HandleFunc("PUT /files/{name}", api.upload)
	mux.HandleFunc("GET /files/{name}", api.download)
	mux.HandleFunc("DELETE /files/{name}", api.remove)
	return mux
}

func (api FileAPI) authenticate(w http.ResponseWriter, r *http.Request) (store.Account, bool) {
	if api.Accounts == nil || api.Files == nil {
		http.Error(w, "file service unavailable", http.StatusServiceUnavailable)
		return store.Account{}, false
	}
	token, ok := bearerToken(r)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return store.Account{}, false
	}
	actor, err := api.Accounts.AuthenticateSession(r.Context(), token)
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return store.Account{}, false
	}
	if actor.ForcePasswordChange {
		http.Error(w, "password change required", http.StatusForbidden)
		return store.Account{}, false
	}
	consented, err := api.Accounts.HasActiveConsent(r.Context(), actor.ID, account.ConsentStorage)
	if err != nil {
		http.Error(w, "storage authorization unavailable", http.StatusInternalServerError)
		return store.Account{}, false
	}
	if !consented {
		http.Error(w, "storage consent required", http.StatusForbidden)
		return store.Account{}, false
	}
	return actor, true
}

func (api FileAPI) list(w http.ResponseWriter, r *http.Request) {
	actor, ok := api.authenticate(w, r)
	if !ok { return }
	items, err := api.Files.ListFiles(actor.ID)
	if err != nil {
		if errors.Is(err, syscall.EROFS) || errors.Is(err, syscall.ENODEV) || errors.Is(err, syscall.ENXIO) || errors.Is(err, syscall.ESTALE) || errors.Is(err, syscall.EIO) {
			http.Error(w, "storage is unavailable", http.StatusServiceUnavailable)
			return
		}
		http.Error(w, "file listing unavailable", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": items, "quota_bytes": actor.QuotaBytes, "used_bytes": actor.UsedBytes})
}

func (api FileAPI) upload(w http.ResponseWriter, r *http.Request) {
	actor, ok := api.authenticate(w, r)
	if !ok { return }
	max := api.MaxUploadBytes
	if max <= 0 { max = 32 << 20 }
	r.Body = http.MaxBytesReader(w, r.Body, max+1)
	name := r.PathValue("name")
	n, err := api.Files.SaveFile(actor.ID, name, r.Body, max,
		func(bytes int64) error { return api.Accounts.ReserveStorageUsage(r.Context(), actor.ID, bytes) },
		func(bytes int64) error { return api.Accounts.ReleaseStorageUsage(r.Context(), actor.ID, bytes) })
	if err != nil {
		switch {
		case errors.Is(err, storage.ErrInvalidFileName):
			http.Error(w, "invalid file name", http.StatusBadRequest)
		case errors.Is(err, storage.ErrFileExists):
			http.Error(w, "file already exists", http.StatusConflict)
		case errors.Is(err, storage.ErrUploadTooLarge):
			http.Error(w, "upload too large", http.StatusRequestEntityTooLarge)
		case errors.Is(err, storage.ErrEmptyUpload):
			http.Error(w, "empty uploads are not allowed", http.StatusBadRequest)
		case errors.Is(err, store.ErrQuotaExceeded):
			http.Error(w, "storage quota exceeded", http.StatusInsufficientStorage)
		case errors.Is(err, syscall.EROFS):
			http.Error(w, "storage is read-only", http.StatusServiceUnavailable)
		case errors.Is(err, syscall.ENODEV), errors.Is(err, syscall.ENXIO), errors.Is(err, syscall.ESTALE), errors.Is(err, syscall.EIO):
			http.Error(w, "storage is unavailable", http.StatusServiceUnavailable)
		case errors.Is(err, syscall.ENOSPC), errors.Is(err, syscall.EDQUOT):
			http.Error(w, "storage capacity exhausted", http.StatusInsufficientStorage)
		case errors.Is(err, store.ErrAccountNotFound):
			http.Error(w, "account unavailable", http.StatusUnauthorized)
		default:
			http.Error(w, "upload failed", http.StatusInternalServerError)
		}
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"name": name, "size": n})
}

func (api FileAPI) remove(w http.ResponseWriter, r *http.Request) {
	actor, ok := api.authenticate(w, r)
	if !ok { return }
	size, err := api.Files.RemoveFile(actor.ID, r.PathValue("name"))
	if err != nil {
		if errors.Is(err, storage.ErrInvalidFileName) {
			http.Error(w, "invalid file name", http.StatusBadRequest)
			return
		}
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ELOOP) {
			http.NotFound(w, r)
			return
		}
		if errors.Is(err, syscall.EROFS) || errors.Is(err, syscall.ENODEV) || errors.Is(err, syscall.ENXIO) || errors.Is(err, syscall.ESTALE) || errors.Is(err, syscall.EIO) {
			http.Error(w, "storage is unavailable", http.StatusServiceUnavailable)
			return
		}
		if errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) {
			http.Error(w, "storage capacity exhausted", http.StatusInsufficientStorage)
			return
		}
		http.Error(w, "file deletion failed", http.StatusInternalServerError)
		return
	}
	if size > 0 {
		if err := api.Accounts.ReleaseStorageUsage(r.Context(), actor.ID, size); err != nil {
			// The file is already gone. Keeping usage charged is conservative:
			// it can reduce available quota, but can never grant excess storage.
			http.Error(w, "file deleted but quota reconciliation is required", http.StatusInternalServerError)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func (api FileAPI) download(w http.ResponseWriter, r *http.Request) {
	actor, ok := api.authenticate(w, r)
	if !ok { return }
	name := r.PathValue("name")
	file, err := api.Files.OpenFile(actor.ID, name)
	if err != nil {
		if errors.Is(err, storage.ErrInvalidFileName) {
			http.Error(w, "invalid file name", http.StatusBadRequest)
			return
		}
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ELOOP) {
			http.NotFound(w, r)
			return
		}
		if errors.Is(err, syscall.ENODEV) || errors.Is(err, syscall.ENXIO) || errors.Is(err, syscall.ESTALE) || errors.Is(err, syscall.EIO) || errors.Is(err, syscall.EROFS) {
			http.Error(w, "storage is unavailable", http.StatusServiceUnavailable)
			return
		}
		http.Error(w, "file download failed", http.StatusInternalServerError)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil { http.Error(w, "file unavailable", http.StatusInternalServerError); return }
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", fmt.Sprintf("%d", info.Size()))
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(name))
	w.Header().Set("Cache-Control", "no-store")
	if _, err := io.Copy(w, file); err != nil {
		// The response may already be committed; do not leak filesystem details.
		return
	}
}

