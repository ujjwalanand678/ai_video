package users

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// LedgerEntry is a row from the credit_ledger table.
type LedgerEntry struct {
	ID        string    `json:"id"`
	Amount    int       `json:"amount"`
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"created_at"`
}

// FindByID fetches a user's profile columns by ID.
func (r *Repository) FindByID(ctx context.Context, id string) (*User, error) {
	u := &User{}
	err := r.pool.QueryRow(ctx,
		`SELECT id, email, COALESCE(password_hash,''), COALESCE(google_id,''), COALESCE(full_name,''), COALESCE(avatar_url,'')
		 FROM users WHERE id = $1`, id).
		Scan(&u.ID, &u.Email, &u.PasswordHash, &u.GoogleID, &u.FullName, &u.AvatarURL)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find user by id: %w", err)
	}
	return u, nil
}

// ActiveTier returns the plan_tier of the user's most recent active
// subscription, defaulting to 'free' when none exists.
func (r *Repository) ActiveTier(ctx context.Context, userID string) (string, error) {
	var tier string
	err := r.pool.QueryRow(ctx,
		`SELECT plan_tier FROM subscriptions
		 WHERE user_id = $1 AND status = 'active' AND (current_period_end IS NULL OR current_period_end > now())
		 ORDER BY created_at DESC LIMIT 1`, userID).Scan(&tier)
	if errors.Is(err, pgx.ErrNoRows) {
		return "free", nil
	}
	if err != nil {
		return "free", fmt.Errorf("get active tier: %w", err)
	}
	return tier, nil
}

// ListLedger returns the user's credit ledger history, newest first.
func (r *Repository) ListLedger(ctx context.Context, userID string, limit, offset int) ([]LedgerEntry, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := r.pool.Query(ctx,
		`SELECT id, amount, reason, created_at FROM credit_ledger
		 WHERE user_id = $1 ORDER BY created_at DESC LIMIT $2 OFFSET $3`,
		userID, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list ledger: %w", err)
	}
	defer rows.Close()

	entries := []LedgerEntry{}
	for rows.Next() {
		var e LedgerEntry
		if err := rows.Scan(&e.ID, &e.Amount, &e.Reason, &e.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan ledger: %w", err)
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}