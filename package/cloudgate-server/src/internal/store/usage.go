package store

import (
	"context"
	"errors"
	"fmt"
)

var ErrQuotaExceeded = errors.New("storage quota exceeded")

// ReserveStorageUsage atomically reserves bytes against a positive quota.
// A zero quota means storage is disabled, not unlimited. Callers must reserve
// before committing a file and release the reservation if the file operation
// fails. SQLite serializes this conditional update with competing uploads.
func (s *AccountStore) ReserveStorageUsage(ctx context.Context, accountID string, bytes int64) error {
	if bytes <= 0 {
		return errors.New("reservation must be positive")
	}
	result, err := s.db.ExecContext(ctx, `
		UPDATE accounts
		SET used_bytes = used_bytes + ?, updated_at = ?
		WHERE id = ? AND status = 'active'
		  AND quota_bytes > 0
		  AND used_bytes <= quota_bytes
		  AND ? <= quota_bytes - used_bytes
	`, bytes, s.now().UTC().Unix(), accountID, bytes)
	if err != nil {
		return fmt.Errorf("reserve storage quota: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 1 {
		return nil
	}
	var exists int
	if err := s.db.QueryRowContext(ctx,
		"SELECT EXISTS(SELECT 1 FROM accounts WHERE id = ? AND status = 'active')",
		accountID).Scan(&exists); err != nil {
		return fmt.Errorf("check storage account: %w", err)
	}
	if exists == 0 {
		return ErrAccountNotFound
	}
	return ErrQuotaExceeded
}

// ReleaseStorageUsage reverses a prior reservation without allowing usage to
// become negative. It is intended for compensating failed file operations.
func (s *AccountStore) ReleaseStorageUsage(ctx context.Context, accountID string, bytes int64) error {
	if bytes <= 0 {
		return errors.New("release must be positive")
	}
	result, err := s.db.ExecContext(ctx, `
		UPDATE accounts
		SET used_bytes = used_bytes - ?, updated_at = ?
		WHERE id = ? AND used_bytes >= ?
	`, bytes, s.now().UTC().Unix(), accountID, bytes)
	if err != nil {
		return fmt.Errorf("release storage quota: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("storage usage release exceeds recorded usage")
	}
	return nil
}


// SetMeasuredStorageUsage replaces the recorded byte count with a measured
// filesystem total during single-process startup reconciliation. Callers must
// ensure file mutations are not being served concurrently.
func (s *AccountStore) SetMeasuredStorageUsage(ctx context.Context, accountID string, bytes int64) error {
	if bytes < 0 {
		return errors.New("measured storage usage cannot be negative")
	}
	result, err := s.db.ExecContext(ctx,
		"UPDATE accounts SET used_bytes = ?, updated_at = ? WHERE id = ?",
		bytes, s.now().UTC().Unix(), accountID)
	if err != nil {
		return fmt.Errorf("reconcile storage usage: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows != 1 {
		return ErrAccountNotFound
	}
	return nil
}
