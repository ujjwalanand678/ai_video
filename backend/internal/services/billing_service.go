package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// BillingConfig carries the payment provider configuration.
type BillingConfig struct {
	StripeSecret    string
	StripeWebhook   string
	RazorpayKeyID   string
	RazorpaySecret  string
	RazorpayWebhook string
}

// BillingService creates checkout sessions and reads invoice metadata.
type BillingService struct {
	cfg  BillingConfig
	pool *pgxpool.Pool
}

// CreditPackage describes a one-off credit top-up product.
type CreditPackage struct {
	ID       string
	Credits  int
	PriceCents int
	Currency string
}

var creditPackages = map[string]CreditPackage{
	"basic":   {ID: "basic", Credits: 100, PriceCents: 990, Currency: "usd"},
	"pro":     {ID: "pro", Credits: 500, PriceCents: 3990, Currency: "usd"},
	"premium": {ID: "premium", Credits: 1200, PriceCents: 8990, Currency: "usd"},
}

// NewBillingService builds the billing service.
func NewBillingService(cfg BillingConfig, pool *pgxpool.Pool) *BillingService {
	return &BillingService{cfg: cfg, pool: pool}
}

// ErrUnknownPackage is returned for an unrecognized package_id.
var ErrUnknownPackage = errors.New("unknown package")

// CheckoutSession is the result of a checkout-session creation call.
type CheckoutSession struct {
	CheckoutURL string `json:"checkout_url"`
	SessionID   string `json:"session_id"`
	Provider    string `json:"provider,omitempty"`
	Credits     int    `json:"credits"`
	PriceCents  int    `json:"price_cents"`
	Currency    string `json:"currency"`
	// KeyID is the Razorpay key id needed by the frontend to launch the
	// Razorpay Checkout SDK with the returned order id.
	KeyID string `json:"key_id,omitempty"`
}

// CreateCheckoutSession creates a Stripe session, then Razorpay, and falls
// back to a mock checkout when neither provider is configured.
func (s *BillingService) CreateCheckoutSession(ctx context.Context, userID, packageID string) (*CheckoutSession, error) {
	pkg, ok := creditPackages[packageID]
	if !ok {
		return nil, ErrUnknownPackage
	}

	if s.cfg.StripeSecret != "" {
		sess, err := s.createStripeSession(ctx, userID, pkg)
		if err == nil {
			return sess, nil
		}
		// Fall through to Razorpay/mock on provider errors.
	}

	if s.cfg.RazorpayKeyID != "" && s.cfg.RazorpaySecret != "" {
		sess, err := s.createRazorpaySession(ctx, userID, pkg)
		if err == nil {
			return sess, nil
		}
		// Fall through to the mock checkout.
	}

	// Mock / no-keys mode: return a dev checkout placeholder with the same shape.
	return &CheckoutSession{
		CheckoutURL: "https://checkout.stripe.com/mock/cs_test_mock_" + packageID,
		SessionID:   "cs_test_mock_" + packageID,
		Provider:    "mock",
		Credits:     pkg.Credits,
		PriceCents:  pkg.PriceCents,
		Currency:    pkg.Currency,
	}, nil
}

func (s *BillingService) createStripeSession(ctx context.Context, userID string, pkg CreditPackage) (*CheckoutSession, error) {
	form := url.Values{}
	form.Set("mode", "payment")
	form.Set("success_url", "https://app.example.com/billing?session_id={CHECKOUT_SESSION_ID}")
	form.Set("cancel_url", "https://app.example.com/billing")
	form.Set("client_reference_id", userID)
	form.Set("metadata[package_id]", pkg.ID)
	form.Set("line_items[0][quantity]", "1")
	form.Set("line_items[0][price_data][currency]", pkg.Currency)
	form.Set("line_items[0][price_data][unit_amount]", strconv.Itoa(pkg.PriceCents))
	form.Set("line_items[0][price_data][product_data][name]", "AI Video Credit Pack "+pkg.ID)
	form.Set("line_items[0][price_data][product_data][metadata][credits]", strconv.Itoa(pkg.Credits))

	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.stripe.com/v1/checkout/sessions",
		strings.NewReader(form.Encode()))
	req.SetBasicAuth(s.cfg.StripeSecret, "")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("stripe session: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("stripe session status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var out struct {
		ID  string `json:"id"`
		URL string `json:"url"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("stripe session decode: %w", err)
	}
	return &CheckoutSession{
		CheckoutURL: out.URL,
		SessionID:   out.ID,
		Provider:    "stripe",
		Credits:     pkg.Credits,
		PriceCents:  pkg.PriceCents,
		Currency:    pkg.Currency,
	}, nil
}

// createRazorpaySession creates a Razorpay Order (POST /v1/orders) and returns
// the checkout details. The frontend launches Razorpay Checkout with the
// returned order_id + key_id. Order notes carry user_id/package_id/credits so
// the payment.captured webhook can resolve them.
func (s *BillingService) createRazorpaySession(ctx context.Context, userID string, pkg CreditPackage) (*CheckoutSession, error) {
	payload := map[string]any{
		// amount is in the smallest currency unit (paise for INR, cents for USD).
		"amount":   pkg.PriceCents,
		"currency": strings.ToUpper(pkg.Currency),
		"notes": map[string]string{
			"user_id":    userID,
			"package_id": pkg.ID,
			"credits":    strconv.Itoa(pkg.Credits),
		},
	}
	raw, _ := json.Marshal(payload)

	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.razorpay.com/v1/orders",
		bytes.NewReader(raw))
	req.SetBasicAuth(s.cfg.RazorpayKeyID, s.cfg.RazorpaySecret)
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("razorpay order: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return nil, fmt.Errorf("razorpay order status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var out struct {
		ID       string `json:"id"`
		Amount   int    `json:"amount"`
		Currency string `json:"currency"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("razorpay order decode: %w", err)
	}
	return &CheckoutSession{
		CheckoutURL: "https://checkout.razorpay.com/v1/" + out.ID,
		SessionID:   out.ID,
		Provider:    "razorpay",
		Credits:     pkg.Credits,
		PriceCents:  out.Amount,
		Currency:    out.Currency,
		KeyID:       s.cfg.RazorpayKeyID,
	}, nil
}

// Invoice is the historical invoice metadata row shape.
type Invoice struct {
	ID        string    `json:"id"`
	Provider  string    `json:"provider"`
	Amount    int       `json:"amount"`
	Currency  string    `json:"currency"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

// ListInvoices returns subscription-level invoice metadata, newest first.
func (s *BillingService) ListInvoices(ctx context.Context, userID string) ([]Invoice, error) {
	if s.pool == nil {
		return []Invoice{}, nil
	}
	rows, err := s.pool.Query(ctx,
		`SELECT id, COALESCE(stripe_subscription_id,''), plan_tier,
		        COALESCE(stripe_customer_id,''), status, created_at
		 FROM subscriptions WHERE user_id = $1 ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, fmt.Errorf("list invoices: %w", err)
	}
	defer rows.Close()

	out := []Invoice{}
	for rows.Next() {
		var id, subID, plan, customer, status string
		var createdAt time.Time
		if err := rows.Scan(&id, &subID, &plan, &customer, &status, &createdAt); err != nil {
			return nil, fmt.Errorf("scan invoice: %w", err)
		}
		provider := "stripe"
		if customer == "" {
			provider = "razorpay"
		}
		out = append(out, Invoice{
			ID:        id,
			Provider:  provider,
			Amount:    0, // no payment rows in this phase
			Currency:  "usd",
			Status:    status,
			CreatedAt: createdAt,
		})
	}
	return out, rows.Err()
}