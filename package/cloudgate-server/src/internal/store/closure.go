package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/q168/CloudGate/cloudgate-server/internal/account"
)

var ErrClosurePending = errors.New("account closure request already pending")

type ClosureRequest struct {
	ID          string     `json:"id"`
	AccountID   string     `json:"account_id"`
	Phone       string     `json:"phone"`
	Status      string     `json:"status"`
	RequestedAt time.Time  `json:"requested_at"`
	ReviewedAt  *time.Time `json:"reviewed_at,omitempty"`
	ReviewedBy  string     `json:"reviewed_by,omitempty"`
}

// RequestAccountClosure records an application only. It does not disable the
// account, revoke sessions, or remove any user data.
func (s *AccountStore) RequestAccountClosure(ctx context.Context, accountID string) error {
	id, err := account.NewUserID()
	if err != nil {
		return err
	}
	now := s.now().UTC().Unix()
	result, err := s.db.ExecContext(ctx, `INSERT INTO account_closure_requests(id,account_id,status,requested_at)
 SELECT ?,id,'pending',? FROM accounts WHERE id=? AND status='active'
 AND NOT EXISTS(SELECT 1 FROM account_closure_requests WHERE account_id=? AND status='pending')`, id, now, accountID, accountID)
	if err != nil {
		var pending int
		qerr := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM account_closure_requests WHERE account_id=? AND status='pending')", accountID).Scan(&pending)
		if qerr == nil && pending == 1 {
			return ErrClosurePending
		}
		return fmt.Errorf("create closure request: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		var exists int
		if err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM accounts WHERE id=? AND status='active')", accountID).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			return ErrAccountNotFound
		}
		return ErrClosurePending
	}
	return nil
}

func (s *AccountStore) ListClosureRequests(ctx context.Context, limit, offset int) ([]ClosureRequest, error) {
	if limit < 1 || limit > 200 || offset < 0 {
		return nil, errors.New("invalid closure page")
	}
	rows, err := s.db.QueryContext(ctx, `SELECT c.id,c.account_id,a.phone,c.status,c.requested_at,c.reviewed_at,COALESCE(c.reviewed_by,'')
 FROM account_closure_requests c JOIN accounts a ON a.id=c.account_id
 ORDER BY CASE c.status WHEN 'pending' THEN 0 ELSE 1 END,c.requested_at DESC LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list closure requests: %w", err)
	}
	defer rows.Close()
	out := make([]ClosureRequest, 0)
	for rows.Next() {
		var x ClosureRequest
		var requested int64
		var reviewed sql.NullInt64
		if err := rows.Scan(&x.ID, &x.AccountID, &x.Phone, &x.Status, &requested, &reviewed, &x.ReviewedBy); err != nil {
			return nil, err
		}
		x.RequestedAt = time.Unix(requested, 0).UTC()
		if reviewed.Valid {
			v := time.Unix(reviewed.Int64, 0).UTC()
			x.ReviewedAt = &v
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// ReviewAccountClosure requires an active administrator. Approval marks the
// account disabled and revokes sessions, but deliberately preserves its row,
// files, and all related records. Rejection leaves the account active.
func (s *AccountStore) ReviewAccountClosure(ctx context.Context, actorID, requestID string, approve bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var role string
	if err := tx.QueryRowContext(ctx, `SELECT r.role FROM account_roles r JOIN accounts a ON a.id=r.account_id
 WHERE r.account_id=? AND r.role IN ('admin','superadmin') AND a.status='active'`, actorID).Scan(&role); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errors.New("administrator privileges required")
		}
		return err
	}
	var accountID string
	if err := tx.QueryRowContext(ctx, "SELECT account_id FROM account_closure_requests WHERE id=? AND status='pending'", requestID).Scan(&accountID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrAccountNotFound
		}
		return err
	}
	now := s.now().UTC().Unix()
	decision := "rejected"
	action := "account.closure_rejected"
	if approve {
		decision = "approved"
		action = "account.closure_approved"
	}
	result, err := tx.ExecContext(ctx, "UPDATE account_closure_requests SET status=?,reviewed_at=?,reviewed_by=? WHERE id=? AND status='pending'", decision, now, actorID, requestID)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrAccountNotFound
	}
	if approve {
		if _, err := tx.ExecContext(ctx, "UPDATE accounts SET status='disabled',updated_at=? WHERE id=? AND status='active'", now, accountID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE sessions SET revoked_at=? WHERE account_id=? AND revoked_at IS NULL", now, accountID); err != nil {
			return err
		}
	}
	if err := insertAudit(ctx, tx, actorID, accountID, action, map[string]string{"request_id": requestID, "decision": decision, "data_deleted": "false"}, now); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit closure review: %w", err)
	}
	return nil
}
