package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/q168/CloudGate/cloudgate-server/internal/account"
)

func TestStorageQuotaReservationIsAtomic(t *testing.T) {
	ctx := context.Background()
	db, err := OpenSQLite(ctx, filepath.Join(privateTestDir(t), "cloudgate.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := Migrate(ctx, db, os.DirFS("../../migrations")); err != nil {
		t.Fatal(err)
	}
	s, err := NewAccountStore(db, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	grants := []ConsentGrant{
		{Kind: account.ConsentWiFi, Version: "1"},
		{Kind: account.ConsentStorage, Version: "1"},
		{Kind: account.ConsentPrivacy, Version: "1"},
	}
	created, err := s.Register(ctx, "13800138000", "a-long-and-unique-password", grants)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetQuota(ctx, created.ID, 100); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := s.ReserveStorageUsage(ctx, created.ID, 20); err == nil {
				mu.Lock()
				successes++
				mu.Unlock()
			} else if !errors.Is(err, ErrQuotaExceeded) {
				t.Errorf("unexpected reservation error: %v", err)
			}
		}()
	}
	wg.Wait()
	if successes != 5 {
		t.Fatalf("successful reservations = %d, want 5", successes)
	}
	var used int64
	if err := db.QueryRowContext(ctx, "SELECT used_bytes FROM accounts WHERE id=?", created.ID).Scan(&used); err != nil {
		t.Fatal(err)
	}
	if used != 100 {
		t.Fatalf("used_bytes = %d, want 100", used)
	}
	if err := s.ReleaseStorageUsage(ctx, created.ID, 20); err != nil {
		t.Fatal(err)
	}
	if err := s.ReserveStorageUsage(ctx, created.ID, 20); err != nil {
		t.Fatalf("reservation after release: %v", err)
	}
}

func TestSetMeasuredStorageUsageReconcilesExactBytes(t *testing.T) {
	ctx := context.Background()
	db, err := OpenSQLite(ctx, filepath.Join(privateTestDir(t), "cloudgate.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := Migrate(ctx, db, os.DirFS("../../migrations")); err != nil {
		t.Fatal(err)
	}
	s, err := NewAccountStore(db, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	grants := []ConsentGrant{
		{Kind: account.ConsentWiFi, Version: "1"},
		{Kind: account.ConsentStorage, Version: "1"},
		{Kind: account.ConsentPrivacy, Version: "1"},
	}
	created, err := s.Register(ctx, "13800138009", "reconcile-storage-password", grants)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetQuota(ctx, created.ID, 1000); err != nil {
		t.Fatal(err)
	}
	if err := s.ReserveStorageUsage(ctx, created.ID, 75); err != nil {
		t.Fatal(err)
	}
	if err := s.SetMeasuredStorageUsage(ctx, created.ID, 23); err != nil {
		t.Fatal(err)
	}
	var used, quota int64
	if err := db.QueryRowContext(ctx, "SELECT used_bytes,quota_bytes FROM accounts WHERE id=?", created.ID).Scan(&used, &quota); err != nil {
		t.Fatal(err)
	}
	if used != 23 || quota != 1000 {
		t.Fatalf("reconciled used/quota = %d/%d, want 23/1000", used, quota)
	}
	if err := s.SetMeasuredStorageUsage(ctx, created.ID, -1); err == nil {
		t.Fatal("negative measured usage was accepted")
	}
}
