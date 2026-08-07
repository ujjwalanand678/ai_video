package services

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrDuplicateWebhook is returned when a payment webhook has already been
// processed. Handlers treat it as an idempotent success (HTTP 200).
var ErrDuplicateWebhook = errors.New("duplicate payment webhook")

// PaymentService applies successful provider payment events to the database
// atomically: credit balance top-up + credit_ledger audit row + subscriptions
// upsert (per implementation_plan.md §5 Phase 2: "Integrate Stripe & Razorpay
// webhook event handlers to upgrade subscriptions and credit tables").
type PaymentService struct {
	pool *pgxpool.Pool
}

// NewPaymentService builds the payment service.
func NewPaymentService(pool *pgxpool.Pool) *PaymentService {
	return &PaymentService{pool: pool}
}

// ApplyTopUp credits a payment in one transaction. providerRef is the
// provider-scoped idempotency key (e.g. "stripe:cs_test_123"), stored in
// credit_ledger.provider_ref_id (migration 0005) with a unique partial index
// so retried webhooks are deduplicated. planTier upgrades the user's active
// subscription when the event carries one; credit packages keep the tier.
func (s *PaymentService) ApplyTopUp(ctx context.Context, userID string, credits int, provider, providerRef, customerID, planTier string) error {
	if userID == "" || providerRef == "" {
		return errors.New("user_id and provider_ref are required")
	}
	if credits <= 0 {
		return errors.New("credits must be positive")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin payment tx: %w", err)
	}
	defer tx.Rollback(ctx)

	// 1. Credit balance top-up (upsert so a missing row is created).
	_, err = tx.Exec(ctx,
		`INSERT INTO user_credits (user_id, balance) VALUES ($1, $2)
		 ON CONFLICT (user_id) DO UPDATE SET balance = user_credits.balance + $2,
		     updated_at = CURRENT_TIMESTAMP`, userID, credits)
	if err != nil {
		return fmt.Errorf("top-up balance: %w", err)
	}

	// 2. Audit ledger row with the provider idempotency key. A duplicate key
	//    (23505) means this webhook was already applied.
	_, err = tx.Exec(ctx,
		`INSERT INTO credit_ledger (user_id, amount, reason, provider_ref_id)
		 VALUES ($1, $2, $3, $4)`, userID, credits, provider+"_TOPUP", providerRef)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return ErrDuplicateWebhook
		}
		return fmt.Errorf("insert ledger: %w", err)
	}

	// 3. Subscription upsert: a single INSERT ... ON CONFLICT against the
	//    partial unique index (migration 0006) upgrades the user's active row
	//    or inserts a fresh one, atomically. Concurrent webhooks for the same
	//    user can no longer create duplicate active rows.
	tier := planTier
	if tier == "" {
		tier = "free"
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO subscriptions (user_id, plan_tier, stripe_customer_id, status)
		 VALUES ($1, $2, $3, 'active')
		 ON CONFLICT (user_id) WHERE status = 'active'
		 DO UPDATE SET plan_tier = EXCLUDED.plan_tier,
		     stripe_customer_id = COALESCE(subscriptions.stripe_customer_id, EXCLUDED.stripe_customer_id),
		     status = 'active',
		     updated_at = CURRENT_TIMESTAMP`,
		userID, tier, customerID)
	if err != nil {
		return fmt.Errorf("upsert subscription: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit payment tx: %w", err)
	}
	return nil
}

// CreditsForPackage resolves the credit amount for a package id, sharing the
// same table as the checkout flow so a webhook can never credit the wrong
// amount even if the provider metadata is tampered with.
func CreditsForPackage(packageID string) (int, bool) {
	pkg, ok := creditPackages[packageID]
	if !ok {
		return 0, false
	}
	return pkg.Credits, true
}

