// Package services implements the business logic layer: credit accounting,
// job ingestion, storage URLs, and billing sessions.
package services

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Sentinel errors for credit operations.
var (
	ErrInsufficientCredits = errors.New("insufficient credits")
	ErrNoCreditRow         = errors.New("no credit row for user")
)

// CreditService manages the credit balance and ledger via the atomic
// deduct_user_credits stored procedure (see migration 0004).
type CreditService struct {
	pool *pgxpool.Pool
}

// NewCreditService builds the credit service.
func NewCreditService(pool *pgxpool.Pool) *CreditService {
	return &CreditService{pool: pool}
}

// Deduct charges p_cost credits from the user by invoking the stored
// procedure. The procedure locks the user_credits row (SELECT ... FOR UPDATE)
// so concurrent deductions cannot overspend.
func (s *CreditService) Deduct(ctx context.Context, userID string, cost int, jobID, reason string) error {
	if cost <= 0 {
		return errors.New("cost must be positive")
	}
	var ok bool
	err := s.pool.QueryRow(ctx,
		`SELECT deduct_user_credits($1, $2, $3, $4)`, userID, cost, jobID, reason).Scan(&ok)
	if err != nil {
		return fmt.Errorf("deduct credits: %w", err)
	}
	if !ok {
		return ErrInsufficientCredits
	}
	return nil
}

// Refund credits a job cancellation back to the user and writes a ledger
// entry with the matching reference_id. Uses an upsert so the balance row is
// created if missing, and a CHECK (balance >= 0) guards against over-refunds.
func (s *CreditService) Refund(ctx context.Context, userID string, amount int, jobID, reason string) error {
	if amount <= 0 {
		return errors.New("amount must be positive")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin refund tx: %w", err)
	}
	defer tx.Rollback(ctx)

	_, err = tx.Exec(ctx,
		`INSERT INTO user_credits (user_id, balance) VALUES ($1, $2)
		 ON CONFLICT (user_id) DO UPDATE SET balance = user_credits.balance + $2,
		     updated_at = CURRENT_TIMESTAMP`, userID, amount)
	if err != nil {
		return fmt.Errorf("refund credits: %w", err)
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO credit_ledger (user_id, amount, reason, reference_id)
		 VALUES ($1, $2, $3, $4)`, userID, amount, reason, jobID)
	if err != nil {
		return fmt.Errorf("refund ledger: %w", err)
	}
	return tx.Commit(ctx)
}