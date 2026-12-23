package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/q168/CloudGate/cloudgate-server/internal/account"
)

var (
	ErrAuthenticationFailed = errors.New("invalid phone number or password")
	ErrInvalidSession       = errors.New("invalid or expired session")
	ErrPhoneRegistered      = errors.New("phone number is already registered")
	ErrAccountNotFound      = errors.New("account not found")
	ErrConsentNotGranted    = errors.New("no active consent grant")
)

const (
	minSessionTTL = 5 * time.Minute
	maxSessionTTL = 30 * 24 * time.Hour
)

type ConsentGrant struct {
	Kind    account.ConsentKind
	Version string
}

type Account struct {
	ID                  string    `json:"id"`
	Phone               string    `json:"phone"`
	Status              string    `json:"status"`
	QuotaBytes          int64     `json:"quota_bytes"`
	UsedBytes           int64     `json:"used_bytes"`
	CreatedAt           time.Time `json:"created_at"`
	ForcePasswordChange bool      `json:"force_password_change"`
}

type Session struct {
	Token               string
	AccountID           string
	ExpiresAt           time.Time
	ForcePasswordChange bool
}

// AccountStore owns account registration, password authentication and
// revocable sessions. HTTP handlers must not bypass this service.
type AccountStore struct {
	db            *sql.DB
	sessionTTL    time.Duration
	dummyHash     string
	passwordVault *account.PasswordVault
	now           func() time.Time
}

func NewAccountStore(db *sql.DB, sessionTTL time.Duration) (*AccountStore, error) {
	if db == nil {
		return nil, errors.New("account database is nil")
	}
	if sessionTTL < minSessionTTL || sessionTTL > maxSessionTTL {
		return nil, fmt.Errorf("session lifetime must be between %s and %s", minSessionTTL, maxSessionTTL)
	}
	dummySecret := make([]byte, 32)
	if _, err := rand.Read(dummySecret); err != nil {
		return nil, fmt.Errorf("initialize authentication timing secret: %w", err)
	}
	dummyHash, err := account.HashPassword(base64.RawURLEncoding.EncodeToString(dummySecret))
	if err != nil {
		return nil, fmt.Errorf("initialize authentication timing hash: %w", err)
	}
	return &AccountStore{db: db, sessionTTL: sessionTTL, dummyHash: dummyHash, now: time.Now}, nil
}

func (s *AccountStore) Register(ctx context.Context, phone, password string, grants []ConsentGrant) (Account, error) {
	if err := account.ValidatePhone(phone); err != nil {
		return Account{}, err
	}
	if err := account.ValidatePassword(password); err != nil {
		return Account{}, err
	}
	kinds := make([]account.ConsentKind, 0, len(grants))
	seen := make(map[account.ConsentKind]bool, len(grants))
	for _, grant := range grants {
		if !grant.Kind.Valid() || seen[grant.Kind] || strings.TrimSpace(grant.Version) == "" || len(grant.Version) > 64 {
			return Account{}, errors.New("invalid or duplicate consent grant")
		}
		seen[grant.Kind] = true
		kinds = append(kinds, grant.Kind)
	}
	if err := account.ValidateConsents(kinds); err != nil {
		return Account{}, err
	}
	id, err := account.NewUserID()
	if err != nil {
		return Account{}, err
	}
	passwordHash, err := account.HashPassword(password)
	if err != nil {
		return Account{}, err
	}
	var passwordCiphertext []byte
	if s.passwordVault != nil {
		passwordCiphertext, err = s.passwordVault.Encrypt(password)
		if err != nil {
			return Account{}, fmt.Errorf("encrypt account password copy: %w", err)
		}
	}
	now := s.now().UTC()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Account{}, fmt.Errorf("begin account registration: %w", err)
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx,
		"INSERT INTO accounts (id, phone, password_hash, password_ciphertext, status, quota_bytes, used_bytes, created_at, updated_at) VALUES (?, ?, ?, ?, 'active', 0, 0, ?, ?)",
		id, phone, passwordHash, passwordCiphertext, now.Unix(), now.Unix())
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return Account{}, ErrPhoneRegistered
		}
		return Account{}, fmt.Errorf("insert account: %w", err)
	}
	for _, grant := range grants {
		consentID, idErr := account.NewUserID()
		if idErr != nil {
			return Account{}, idErr
		}
		_, err = tx.ExecContext(ctx,
			"INSERT INTO consent_records (id, account_id, consent_kind, document_version, granted_at, revoked_at) VALUES (?, ?, ?, ?, ?, NULL)",
			consentID, id, string(grant.Kind), grant.Version, now.Unix())
		if err != nil {
			return Account{}, fmt.Errorf("insert consent record: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return Account{}, fmt.Errorf("commit account registration: %w", err)
	}
	return Account{ID: id, Phone: phone, Status: "active", CreatedAt: now}, nil
}

func (s *AccountStore) Login(ctx context.Context, phone, password string) (Session, error) {
	if err := account.ValidatePhone(phone); err != nil {
		_ = account.VerifyPassword(password, s.dummyHash)
		return Session{}, ErrAuthenticationFailed
	}
	if err := account.ValidatePassword(password); err != nil {
		return Session{}, ErrAuthenticationFailed
	}
	var id, passwordHash, status string
	var forceChange int
	err := s.db.QueryRowContext(ctx, "SELECT id, password_hash, status, force_password_change FROM accounts WHERE phone = ?", phone).Scan(&id, &passwordHash, &status, &forceChange)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			_ = account.VerifyPassword(password, s.dummyHash)
			return Session{}, ErrAuthenticationFailed
		}
		return Session{}, fmt.Errorf("lookup account: %w", err)
	}
	verifyErr := account.VerifyPassword(password, passwordHash)
	if verifyErr != nil || status != "active" {
		return Session{}, ErrAuthenticationFailed
	}
	token, err := account.NewSessionToken()
	if err != nil {
		return Session{}, err
	}
	hash := account.SessionTokenHash(token)
	now := s.now().UTC()
	expires := now.Add(s.sessionTTL)
	_, err = s.db.ExecContext(ctx,
		"INSERT INTO sessions (token_hash, account_id, created_at, expires_at, revoked_at) VALUES (?, ?, ?, ?, NULL)",
		hash[:], id, now.Unix(), expires.Unix())
	if err != nil {
		return Session{}, fmt.Errorf("create account session: %w", err)
	}
	return Session{Token: token, AccountID: id, ExpiresAt: expires, ForcePasswordChange: forceChange == 1}, nil
}

func (s *AccountStore) AuthenticateSession(ctx context.Context, token string) (Account, error) {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) != account.SessionTokenBytes {
		return Account{}, ErrInvalidSession
	}
	hash := account.SessionTokenHash(token)
	now := s.now().UTC().Unix()
	var result Account
	var createdAt int64
	var forceChange int
	err = s.db.QueryRowContext(ctx,
		"SELECT a.id, a.phone, a.status, a.quota_bytes, a.used_bytes, a.created_at, a.force_password_change FROM sessions s JOIN accounts a ON a.id = s.account_id WHERE s.token_hash = ? AND s.revoked_at IS NULL AND s.expires_at > ? AND a.status = 'active'",
		hash[:], now).Scan(&result.ID, &result.Phone, &result.Status, &result.QuotaBytes, &result.UsedBytes, &createdAt, &forceChange)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Account{}, ErrInvalidSession
		}
		return Account{}, fmt.Errorf("authenticate session: %w", err)
	}
	result.CreatedAt = time.Unix(createdAt, 0).UTC()
	result.ForcePasswordChange = forceChange == 1
	return result, nil
}

func (s *AccountStore) RevokeSession(ctx context.Context, token string) error {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) != account.SessionTokenBytes {
		return ErrInvalidSession
	}
	hash := account.SessionTokenHash(token)
	_, err = s.db.ExecContext(ctx,
		"UPDATE sessions SET revoked_at = ? WHERE token_hash = ? AND revoked_at IS NULL",
		s.now().UTC().Unix(), hash[:])
	if err != nil {
		return fmt.Errorf("revoke account session: %w", err)
	}
	return nil
}

// GrantConsent records a new versioned grant. Historical grants are retained;
// the partial unique index requires any previous active grant to be revoked.
func (s *AccountStore) GrantConsent(ctx context.Context, accountID string, kind account.ConsentKind, version string) error {
	if !kind.Valid() || strings.TrimSpace(version) == "" || len(version) > 64 {
		return errors.New("invalid consent grant")
	}
	id, err := account.NewUserID()
	if err != nil {
		return err
	}
	result, err := s.db.ExecContext(ctx,
		"INSERT INTO consent_records (id, account_id, consent_kind, document_version, granted_at, revoked_at) SELECT ?, id, ?, ?, ?, NULL FROM accounts WHERE id = ? AND status = 'active'",
		id, string(kind), version, s.now().UTC().Unix(), accountID)
	if err != nil {
		return fmt.Errorf("record consent grant: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return ErrAccountNotFound
	}
	return nil
}

// RevokeConsent revokes the currently active grant without deleting its audit
// record. Wi-Fi and storage authorization checks remain independent.
func (s *AccountStore) RevokeConsent(ctx context.Context, accountID string, kind account.ConsentKind) error {
	if !kind.Valid() {
		return errors.New("invalid consent kind")
	}
	result, err := s.db.ExecContext(ctx,
		"UPDATE consent_records SET revoked_at = ? WHERE account_id = ? AND consent_kind = ? AND revoked_at IS NULL",
		s.now().UTC().Unix(), accountID, string(kind))
	if err != nil {
		return fmt.Errorf("revoke consent: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return ErrConsentNotGranted
	}
	return nil
}

func (s *AccountStore) HasActiveConsent(ctx context.Context, accountID string, kind account.ConsentKind) (bool, error) {
	if !kind.Valid() {
		return false, errors.New("invalid consent kind")
	}
	var exists bool
	err := s.db.QueryRowContext(ctx,
		"SELECT EXISTS(SELECT 1 FROM consent_records WHERE account_id = ? AND consent_kind = ? AND revoked_at IS NULL)",
		accountID, string(kind)).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check consent: %w", err)
	}
	return exists, nil
}

func (s *AccountStore) SetQuota(ctx context.Context, accountID string, quotaBytes int64) error {
	if quotaBytes < 0 {
		return errors.New("quota cannot be negative")
	}
	result, err := s.db.ExecContext(ctx,
		"UPDATE accounts SET quota_bytes = ?, updated_at = ? WHERE id = ? AND status != 'deleted'",
		quotaBytes, s.now().UTC().Unix(), accountID)
	if err != nil {
		return fmt.Errorf("set account quota: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return ErrAccountNotFound
	}
	return nil
}

func (s *AccountStore) DisableAccount(ctx context.Context, accountID string) error {
	return s.changeAccountStatus(ctx, accountID, "disabled")
}

func (s *AccountStore) DeleteAccount(ctx context.Context, accountID string) error {
	return s.changeAccountStatus(ctx, accountID, "deleted")
}

func (s *AccountStore) changeAccountStatus(ctx context.Context, accountID, status string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin account status change: %w", err)
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx,
		"UPDATE accounts SET status = ?, updated_at = ? WHERE id = ? AND status != 'deleted'",
		status, s.now().UTC().Unix(), accountID)
	if err != nil {
		return fmt.Errorf("change account status: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return ErrAccountNotFound
	}
	_, err = tx.ExecContext(ctx,
		"UPDATE sessions SET revoked_at = ? WHERE account_id = ? AND revoked_at IS NULL",
		s.now().UTC().Unix(), accountID)
	if err != nil {
		return fmt.Errorf("revoke account sessions: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit account status change: %w", err)
	}
	return nil
}
