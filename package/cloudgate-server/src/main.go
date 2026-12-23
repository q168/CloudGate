package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/q168/CloudGate/cloudgate-server/internal/account"
	"github.com/q168/CloudGate/cloudgate-server/internal/httpapi"
	"github.com/q168/CloudGate/cloudgate-server/internal/storage"
	"github.com/q168/CloudGate/cloudgate-server/internal/store"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:9080", "diagnostic listen address (loopback only)")
	dataDir := flag.String("data-dir", "/mnt/cloudgate", "CloudGate persistent data directory")
	bootstrapPhone := flag.String("bootstrap-admin-phone", "", "create the first superadmin once, then exit")
	flag.Parse()

	host, _, err := net.SplitHostPort(*listen)
	if err != nil {
		log.Fatalf("invalid listen address: %v", err)
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		log.Fatal("refusing to expose diagnostic service outside loopback")
	}

	mux := http.NewServeMux()
	var readinessDB interface{ PingContext(context.Context) error }
	var startupMountIdentity string
	servicesReady := false

	// Keep diagnostics available when the data disk is absent, but never
	// initialize account storage on the router overlay.
	var unavailable http.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "persistent storage is not ready", http.StatusServiceUnavailable)
	})
	var adminRoutes http.Handler = unavailable
	var authRoutes http.Handler = unavailable
	var fileRoutes http.Handler = unavailable
	if mountErr := verifyPersistentMount(*dataDir, "/proc/self/mountinfo"); mountErr == nil {
		startupMountIdentity, err = persistentMountIdentity(*dataDir, "/proc/self/mountinfo")
		if err != nil {
			log.Fatalf("identify CloudGate persistent mount: %v", err)
		}
		// Only after proving this is the exact mounted data filesystem, lock
		// its root down. OpenSQLite and the file store require a private root;
		// never chmod a fallback directory on the router overlay.
		if chmodErr := os.Chmod(*dataDir, 0700); chmodErr != nil {
			log.Fatalf("secure CloudGate data directory permissions: %v", chmodErr)
		}
		db, dbErr := store.OpenSQLite(context.Background(), filepath.Join(*dataDir, "cloudgate.db"))
		if dbErr != nil {
			log.Fatalf("open CloudGate database: %v", dbErr)
		}
		migrationFS, fsErr := embeddedMigrations()
		if fsErr != nil {
			log.Fatalf("load CloudGate migrations: %v", fsErr)
		}
		if migrateErr := store.Migrate(context.Background(), db, migrationFS); migrateErr != nil {
			log.Fatalf("migrate CloudGate database: %v", migrateErr)
		}
		accountStore, storeErr := store.NewAccountStore(db, 24*time.Hour)
		if storeErr != nil {
			log.Fatalf("initialize account store: %v", storeErr)
		}
		vaultKey, keyErr := account.LoadOrCreatePasswordVaultKey("/etc/cloudgate/password.key")
		if keyErr != nil {
			log.Fatalf("initialize password vault key: %v", keyErr)
		}
		passwordVault, vaultErr := account.NewPasswordVault(vaultKey)
		if vaultErr != nil {
			log.Fatalf("initialize password vault: %v", vaultErr)
		}
		accountStore.SetPasswordVault(passwordVault)
		fileStore, fileStoreErr := storage.New(*dataDir)
		if fileStoreErr != nil {
			log.Fatalf("initialize CloudGate file storage: %v", fileStoreErr)
		}
		removedStaging, cleanupErr := fileStore.CleanupStagedUploads()
		if cleanupErr != nil {
			log.Fatalf("clean abandoned CloudGate uploads: %v", cleanupErr)
		}
		if removedStaging > 0 {
			log.Printf("removed %d abandoned upload staging files", removedStaging)
		}
		if err := reconcileStorageUsage(context.Background(), accountStore, fileStore); err != nil {
			log.Fatalf("reconcile CloudGate storage usage: %v", err)
		}
		if *bootstrapPhone != "" {
			randomPassword := make([]byte, 24)
			if _, err := rand.Read(randomPassword); err != nil {
				log.Fatalf("generate bootstrap password: %v", err)
			}
			bootstrapPassword := base64.RawURLEncoding.EncodeToString(randomPassword)
			created, err := accountStore.BootstrapSuperadmin(context.Background(), *bootstrapPhone, bootstrapPassword)
			if err != nil {
				log.Fatalf("bootstrap superadmin: %v", err)
			}
			fmt.Printf("CloudGate superadmin created for %s (id %s)\nTemporary password (shown once): %s\nChange it immediately after first login.\n", created.Phone, created.ID, bootstrapPassword)
			return
		}
		adminRoutes = (httpapi.AdminAPI{Accounts: accountStore}).Handler()
		authRoutes = (httpapi.AuthAPI{Accounts: accountStore, Limiter: httpapi.NewRateLimiter(4096)}).Handler()
		fileRoutes = (httpapi.FileAPI{Accounts: accountStore, Files: fileStore, MaxUploadBytes: 32 << 20}).Handler()
		readinessDB = db
		servicesReady = true
		defer db.Close()
	} else {
		log.Printf("administrator, authentication, and file APIs remain disabled because persistent storage was not mounted at process startup; mount the intended disk and restart CloudGate: %v", mountErr)
	}
	// A mount identity change invalidates every open database/storage handle.
	// Exit so procd can restart the service against the newly mounted disk.
	// When the disk was absent at startup, this also triggers a restart as soon
	// as the intended mount appears, enabling recovery without manual action.
	go watchPersistentMountIdentity(*dataDir, "/proc/self/mountinfo", startupMountIdentity, 2*time.Second)

	guardedAdmin := persistentMountGuardForIdentity(*dataDir, "/proc/self/mountinfo", startupMountIdentity, adminRoutes)
	guardedAuth := persistentMountGuardForIdentity(*dataDir, "/proc/self/mountinfo", startupMountIdentity, authRoutes)
	guardedFiles := persistentMountGuardForIdentity(*dataDir, "/proc/self/mountinfo", startupMountIdentity, fileRoutes)
	mux.Handle("/admin/", guardedAdmin)
	mux.Handle("/auth/", guardedAuth)
	mux.Handle("/files", guardedFiles)
	mux.Handle("/files/", guardedFiles)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.Handle("GET /readyz", readinessHandler(*dataDir, "/proc/self/mountinfo", startupMountIdentity, servicesReady, readinessDB))

	server := &http.Server{
		Addr:              *listen,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       2 * time.Minute,
		WriteTimeout:      2 * time.Minute,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-stop
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(ctx); err != nil {
			log.Printf("graceful shutdown: %v", err)
		}
	}()

	log.Printf("CloudGate diagnostic service listening on %s", *listen)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("HTTP server: %v", err)
	}
}

// watchPersistentMountIdentity terminates this process when the persistent
// mount becomes available after an unavailable startup, disappears, or is
// replaced. The init supervisor then starts a fresh process which reopens the
// database and storage only after verifying the new mount identity.
func watchPersistentMountIdentity(dataDir, mountInfoPath, expectedIdentity string, interval time.Duration) {
	if interval <= 0 {
		interval = 2 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for range ticker.C {
		current, err := persistentMountIdentity(dataDir, mountInfoPath)
		if mountIdentityRequiresRestart(expectedIdentity, current, err) {
			if expectedIdentity == "" && err == nil {
				log.Printf("persistent storage appeared after startup; restarting CloudGate to initialize against the mounted disk")
			} else if err != nil {
				log.Printf("persistent storage became unavailable; restarting CloudGate under supervisor: %v", err)
			} else {
				log.Printf("persistent storage mount identity changed; restarting CloudGate to reopen storage safely")
			}
			os.Exit(1)
		}
	}
}

// mountIdentityRequiresRestart deliberately does not adopt a new identity in
// place: all existing DB and filesystem handles belong to the old mount.
func mountIdentityRequiresRestart(expectedIdentity, currentIdentity string, err error) bool {
	if expectedIdentity == "" {
		return err == nil && currentIdentity != ""
	}
	return err != nil || currentIdentity != expectedIdentity
}

// readinessPinger is the minimal database capability required by the readiness
// endpoint. Keeping it narrow makes the failure modes independently testable.
type readinessPinger interface {
	PingContext(context.Context) error
}

// readinessHandler reports ready only after service initialization, exact
// persistent-mount verification, and a successful bounded database ping.
func readinessHandler(dataDir, mountInfoPath, expectedMountIdentity string, servicesReady bool, db readinessPinger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !servicesReady || db == nil || expectedMountIdentity == "" {
			http.Error(w, "CloudGate services are not initialized", http.StatusServiceUnavailable)
			return
		}
		currentMountIdentity, mountErr := persistentMountIdentity(dataDir, mountInfoPath)
		if mountErr != nil {
			log.Printf("persistent storage mount is not ready: %v", mountErr)
			http.Error(w, "persistent storage is not mounted as expected", http.StatusServiceUnavailable)
			return
		}
		if currentMountIdentity != expectedMountIdentity {
			log.Printf("persistent storage mount identity changed after startup")
			http.Error(w, "persistent storage is not mounted as expected", http.StatusServiceUnavailable)
			return
		}
		info, statErr := os.Lstat(dataDir)
		if statErr != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
			http.Error(w, "persistent storage is not secure", http.StatusServiceUnavailable)
			return
		}
		pingCtx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := db.PingContext(pingCtx); err != nil {
			log.Printf("CloudGate database not ready: %v", err)
			http.Error(w, "CloudGate database is not ready", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ready\n"))
	})
}

// reconcileStorageUsage runs before HTTP routes are enabled, so the measured
// filesystem totals cannot race with uploads or deletes. Missing user
// directories measure as zero; quota limits and all account/file records stay
// intact. Any unreadable account directory aborts startup rather than silently
// undercounting storage.
func reconcileStorageUsage(ctx context.Context, accounts *store.AccountStore, files *storage.Store) error {
	const pageSize = 200
	for offset := 0; ; offset += pageSize {
		items, err := accounts.ListAccounts(ctx, pageSize, offset)
		if err != nil {
			return fmt.Errorf("list accounts for storage reconciliation: %w", err)
		}
		for _, item := range items {
			total, err := files.MeasureUsage(item.ID)
			if err != nil {
				return fmt.Errorf("measure account %s storage: %w", item.ID, err)
			}
			if err := accounts.SetMeasuredStorageUsage(ctx, item.ID, total); err != nil {
				return fmt.Errorf("record measured usage for account %s: %w", item.ID, err)
			}
		}
		if len(items) < pageSize {
			return nil
		}
	}
}
