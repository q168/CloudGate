package store

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/q168/CloudGate/cloudgate-server/internal/account"
)

var (
	ErrSuperadminRequired = errors.New("superadmin privileges required")
	ErrAdminRequired      = errors.New("administrator privileges required")
	ErrInvalidQuota       = errors.New("quota cannot be negative")
	ErrInvalidRole        = errors.New("invalid administrator role")
	ErrLastSuperadmin     = errors.New("cannot remove the last active superadmin")
)

type AdminAccount struct {
	Account
	Role                string `json:"role"`
	ForcePasswordChange bool   `json:"force_password_change"`
}

type AuditEvent struct {
	ID        string          `json:"id"`
	ActorID   string          `json:"actor_id"`
	SubjectID string          `json:"subject_id"`
	Action    string          `json:"action"`
	Details   json.RawMessage `json:"details"`
	CreatedAt time.Time       `json:"created_at"`
}

func (s *AccountStore) Role(ctx context.Context, accountID string) (string, error) {
	var role string
	err := s.db.QueryRowContext(ctx,
		"SELECT role FROM account_roles WHERE account_id = ? AND EXISTS (SELECT 1 FROM accounts WHERE id = ? AND status = 'active')",
		accountID, accountID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("lookup account role: %w", err)
	}
	return role, nil
}

// GrantRole permits only an existing superadmin to grant, change, or revoke roles.
// The special role "user" removes the account_roles row. Initial superadmin
// provisioning is intentionally an offline bootstrap step.
func (s *AccountStore) GrantRole(ctx context.Context, actorID, subjectID, role string) error {
	if role != "user" && role != "admin" && role != "superadmin" {
		return ErrInvalidRole
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin role change: %w", err)
	}
	defer tx.Rollback()
	var actorRole string
	if err := tx.QueryRowContext(ctx, "SELECT r.role FROM account_roles r JOIN accounts a ON a.id=r.account_id WHERE r.account_id=? AND r.role='superadmin' AND a.status='active'", actorID).Scan(&actorRole); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrSuperadminRequired
		}
		return fmt.Errorf("verify superadmin: %w", err)
	}
	// Refuse to demote the final active superadmin. Check inside the same
	// transaction as the role update so the guard and change share a DB snapshot.
	if role != "superadmin" {
		var currentRole string
		err := tx.QueryRowContext(ctx, "SELECT r.role FROM account_roles r JOIN accounts a ON a.id=r.account_id WHERE r.account_id=? AND a.status='active'", subjectID).Scan(&currentRole)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("load subject role: %w", err)
		}
		if currentRole == "superadmin" {
			var count int
			if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM account_roles r JOIN accounts a ON a.id=r.account_id WHERE r.role='superadmin' AND a.status='active'").Scan(&count); err != nil {
				return fmt.Errorf("count active superadmins: %w", err)
			}
			if count <= 1 {
				return ErrLastSuperadmin
			}
		}
	}
	now := s.now().UTC().Unix()
	var result sql.Result
	if role == "user" {
		result, err = tx.ExecContext(ctx, "DELETE FROM account_roles WHERE account_id=? AND EXISTS (SELECT 1 FROM accounts WHERE id=? AND status='active')", subjectID, subjectID)
	} else {
		result, err = tx.ExecContext(ctx,
			"INSERT INTO account_roles(account_id, role, granted_at, granted_by) SELECT id, ?, ?, ? FROM accounts WHERE id=? AND status='active' ON CONFLICT(account_id) DO UPDATE SET role=excluded.role, granted_at=excluded.granted_at, granted_by=excluded.granted_by",
			role, now, actorID, subjectID)
	}
	if err != nil {
		return fmt.Errorf("grant administrator role: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		if role != "user" {
			return ErrAccountNotFound
		}
		var active int
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM accounts WHERE id=? AND status='active')", subjectID).Scan(&active); err != nil {
			return err
		}
		if active != 1 {
			return ErrAccountNotFound
		}
	}
	if err := insertAudit(ctx, tx, actorID, subjectID, "account.role_changed", map[string]string{"role": role}, now); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit role change: %w", err)
	}
	return nil
}

// ListAccounts returns a bounded page for an authenticated administrator.
// The caller must enforce administrator authorization before invoking it.
func (s *AccountStore) ListAccounts(ctx context.Context, limit, offset int) ([]AdminAccount, error) {
	if limit < 1 || limit > 200 || offset < 0 {
		return nil, errors.New("invalid account page")
	}
	rows, err := s.db.QueryContext(ctx,
		"SELECT a.id,a.phone,a.status,a.quota_bytes,a.used_bytes,a.created_at,COALESCE(r.role,''),a.force_password_change FROM accounts a LEFT JOIN account_roles r ON r.account_id=a.id ORDER BY a.created_at DESC,a.id LIMIT ? OFFSET ?",
		limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list accounts: %w", err)
	}
	defer rows.Close()
	result := make([]AdminAccount, 0)
	for rows.Next() {
		var item AdminAccount
		var created int64
		var force int
		if err := rows.Scan(&item.ID, &item.Phone, &item.Status, &item.QuotaBytes, &item.UsedBytes, &created, &item.Role, &force); err != nil {
			return nil, fmt.Errorf("scan account: %w", err)
		}
		item.CreatedAt = time.Unix(created, 0).UTC()
		item.ForcePasswordChange = force == 1
		result = append(result, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate accounts: %w", err)
	}
	return result, nil
}

// SetAccountQuota changes an account's storage limit and records an audit event.
func (s *AccountStore) SetAccountQuota(ctx context.Context, actorID, subjectID string, quotaBytes int64) error {
	if quotaBytes < 0 {
		return ErrInvalidQuota
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin quota update: %w", err)
	}
	defer tx.Rollback()
	var role string
	err = tx.QueryRowContext(ctx, "SELECT r.role FROM account_roles r JOIN accounts a ON a.id=r.account_id WHERE r.account_id=? AND r.role IN ('admin','superadmin') AND a.status='active'", actorID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrAdminRequired
	}
	if err != nil {
		return fmt.Errorf("verify administrator: %w", err)
	}
	now := s.now().UTC().Unix()
	result, err := tx.ExecContext(ctx, "UPDATE accounts SET quota_bytes=?,updated_at=? WHERE id=? AND status!='deleted'", quotaBytes, now, subjectID)
	if err != nil {
		return fmt.Errorf("update account quota: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return ErrAccountNotFound
	}
	if err := insertAudit(ctx, tx, actorID, subjectID, "account.quota_changed", map[string]int64{"quota_bytes": quotaBytes}, now); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit quota update: %w", err)
	}
	return nil
}

// SetAccountPassword lets an active administrator replace a user's password.
// The plaintext is hashed for login and separately encrypted for the local
// superadmin password-view feature. All existing sessions are revoked atomically.
func (s *AccountStore) SetAccountPassword(ctx context.Context, actorID, subjectID, password string, forceChange bool) error {
	if err := account.ValidatePassword(password); err != nil {
		return err
	}
	hash, err := account.HashPassword(password)
	if err != nil {
		return err
	}
	var ciphertext []byte
	if s.passwordVault != nil {
		ciphertext, err = s.passwordVault.Encrypt(password)
		if err != nil {
			return fmt.Errorf("encrypt password copy: %w", err)
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin password update: %w", err)
	}
	defer tx.Rollback()
	var role string
	err = tx.QueryRowContext(ctx, "SELECT r.role FROM account_roles r JOIN accounts a ON a.id=r.account_id WHERE r.account_id=? AND r.role IN ('admin','superadmin') AND a.status='active'", actorID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("administrator privileges required")
	}
	if err != nil {
		return fmt.Errorf("verify administrator: %w", err)
	}
	now := s.now().UTC().Unix()
	result, err := tx.ExecContext(ctx, "UPDATE accounts SET password_hash=?,password_ciphertext=?,force_password_change=?,updated_at=? WHERE id=? AND status='active'", hash, ciphertext, boolInt(forceChange), now, subjectID)
	if err != nil {
		return fmt.Errorf("update account password: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return ErrAccountNotFound
	}
	if _, err = tx.ExecContext(ctx, "UPDATE sessions SET revoked_at=? WHERE account_id=? AND revoked_at IS NULL", now, subjectID); err != nil {
		return fmt.Errorf("revoke sessions after password change: %w", err)
	}
	if err := insertAudit(ctx, tx, actorID, subjectID, "account.password_reset", map[string]bool{"force_change": forceChange}, now); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit password update: %w", err)
	}
	return nil
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func insertAudit(ctx context.Context, tx *sql.Tx, actorID, subjectID, action string, details any, now int64) error {
	id, err := account.NewUserID()
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(details)
	if err != nil {
		return fmt.Errorf("encode audit details: %w", err)
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO security_audit(id,actor_id,subject_id,action,details,created_at) VALUES(?,?,?,?,?,?)", id, actorID, subjectID, action, string(encoded), now)
	if err != nil {
		return fmt.Errorf("write security audit: %w", err)
	}
	return nil
}

func (s *AccountStore) ListAudit(ctx context.Context, limit, offset int) ([]AuditEvent, error) {
	if limit < 1 || limit > 200 || offset < 0 {
		return nil, errors.New("invalid audit page")
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id,COALESCE(actor_id,''),COALESCE(subject_id,''),action,details,created_at FROM security_audit ORDER BY created_at DESC,id DESC LIMIT ? OFFSET ?", limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list security audit: %w", err)
	}
	defer rows.Close()
	events := make([]AuditEvent, 0)
	for rows.Next() {
		var e AuditEvent
		var details string
		var created int64
		if err := rows.Scan(&e.ID, &e.ActorID, &e.SubjectID, &e.Action, &details, &created); err != nil {
			return nil, err
		}
		e.Details = json.RawMessage(details)
		e.CreatedAt = time.Unix(created, 0).UTC()
		events = append(events, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return events, nil
}

func (s *AccountStore) SetPasswordVault(vault *account.PasswordVault) { s.passwordVault = vault }

// RevealAccountPassword is restricted to the superadmin role and audits each
// successful reveal. The decrypted value is returned only to the caller.
func (s *AccountStore) RevealAccountPassword(ctx context.Context, actorID, subjectID string) (string, error) {
	if s.passwordVault == nil {
		return "", errors.New("password vault is unavailable")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("begin password reveal audit: %w", err)
	}
	defer tx.Rollback()
	var role string
	if err := tx.QueryRowContext(ctx, "SELECT r.role FROM account_roles r JOIN accounts a ON a.id=r.account_id WHERE r.account_id=? AND r.role='superadmin' AND a.status='active'", actorID).Scan(&role); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrSuperadminRequired
		}
		return "", fmt.Errorf("verify superadmin: %w", err)
	}
	var ciphertext []byte
	if err := tx.QueryRowContext(ctx, "SELECT password_ciphertext FROM accounts WHERE id=? AND status!='deleted'", subjectID).Scan(&ciphertext); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrAccountNotFound
		}
		return "", fmt.Errorf("load encrypted password: %w", err)
	}
	password, err := s.passwordVault.Decrypt(ciphertext)
	if err != nil {
		return "", err
	}
	if err := insertAudit(ctx, tx, actorID, subjectID, "account.password_viewed", map[string]string{"method": "superadmin_reveal"}, s.now().UTC().Unix()); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("commit password reveal audit: %w", err)
	}
	return password, nil
}

func (s *AccountStore) ChangeOwnPassword(ctx context.Context, accountID, sessionToken, password string) error {
	if err := account.ValidatePassword(password); err != nil {
		return err
	}
	hash, err := account.HashPassword(password)
	if err != nil {
		return err
	}
	var ciphertext []byte
	if s.passwordVault != nil {
		ciphertext, err = s.passwordVault.Encrypt(password)
		if err != nil {
			return fmt.Errorf("encrypt password copy: %w", err)
		}
	}
	raw, err := base64.RawURLEncoding.DecodeString(sessionToken)
	if err != nil || len(raw) != account.SessionTokenBytes {
		return ErrInvalidSession
	}
	tokenHash := account.SessionTokenHash(sessionToken)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin self password change: %w", err)
	}
	defer tx.Rollback()
	var exists int
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sessions WHERE token_hash=? AND account_id=? AND revoked_at IS NULL AND expires_at>?)", tokenHash[:], accountID, s.now().UTC().Unix()).Scan(&exists); err != nil {
		return fmt.Errorf("verify current session: %w", err)
	}
	if exists != 1 {
		return ErrInvalidSession
	}
	now := s.now().UTC().Unix()
	if _, err := tx.ExecContext(ctx, "UPDATE accounts SET password_hash=?,password_ciphertext=?,force_password_change=0,updated_at=? WHERE id=? AND status='active'", hash, ciphertext, now, accountID); err != nil {
		return fmt.Errorf("update own password: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "UPDATE sessions SET revoked_at=? WHERE account_id=? AND token_hash!=? AND revoked_at IS NULL", now, accountID, tokenHash[:]); err != nil {
		return fmt.Errorf("revoke other sessions: %w", err)
	}
	if err := insertAudit(ctx, tx, accountID, accountID, "account.password_changed", map[string]string{"method": "self_service"}, now); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit self password change: %w", err)
	}
	return nil
}
