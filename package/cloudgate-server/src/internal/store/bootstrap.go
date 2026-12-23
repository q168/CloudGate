package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/q168/CloudGate/cloudgate-server/internal/account"
)

// BootstrapSuperadmin creates the first privileged account exactly once.
// It is intended for an offline, operator-invoked bootstrap command only.
func (s *AccountStore) BootstrapSuperadmin(ctx context.Context, phone, password string) (Account, error) {
	if err := account.ValidatePhone(phone); err != nil {
		return Account{}, err
	}
	hash, err := account.HashPassword(password)
	if err != nil {
		return Account{}, err
	}
	var ciphertext []byte
	if s.passwordVault != nil {
		ciphertext, err = s.passwordVault.Encrypt(password)
		if err != nil {
			return Account{}, fmt.Errorf("encrypt bootstrap password: %w", err)
		}
	}
	id, err := account.NewUserID()
	if err != nil {
		return Account{}, err
	}
	now := s.now().UTC()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Account{}, fmt.Errorf("begin superadmin bootstrap: %w", err)
	}
	defer tx.Rollback()
	var exists int
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM account_roles WHERE role='superadmin')").Scan(&exists); err != nil {
		return Account{}, fmt.Errorf("check existing superadmin: %w", err)
	}
	if exists != 0 {
		return Account{}, errors.New("superadmin is already bootstrapped")
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO accounts(id,phone,password_hash,password_ciphertext,status,quota_bytes,used_bytes,created_at,updated_at,force_password_change) VALUES(?,?,?,?,'active',0,0,?,?,1)", id, phone, hash, ciphertext, now.Unix(), now.Unix()); err != nil {
		if err == sql.ErrNoRows {
			return Account{}, ErrPhoneRegistered
		}
		return Account{}, fmt.Errorf("create bootstrap account: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO account_roles(account_id,role,granted_at,granted_by) VALUES(?,'superadmin',?,NULL)", id, now.Unix()); err != nil {
		return Account{}, fmt.Errorf("grant bootstrap role: %w", err)
	}
	if err := insertAudit(ctx, tx, id, id, "account.superadmin_bootstrapped", map[string]string{"method": "offline_cli"}, now.Unix()); err != nil {
		return Account{}, err
	}
	if err := tx.Commit(); err != nil {
		return Account{}, fmt.Errorf("commit superadmin bootstrap: %w", err)
	}
	return Account{ID: id, Phone: phone, Status: "active", CreatedAt: now}, nil
}
