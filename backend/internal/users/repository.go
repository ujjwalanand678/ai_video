// Package users provides PostgreSQL persistence for users, password resets,
// and the transactional signup-credit grant (50 free credits).
package users

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

// Sentinel errors returned by the repository.
var (
	ErrNotFound           = errors.New("user not found")
	ErrEmailTaken         = errors.New("email already registered")
	ErrInvalidCredentials = errors.New("invalid credentials")
)

// User is a row from the users table.
type User struct {
	ID           string
	Email        string
	PasswordHash string
	GoogleID     string
	FullName     string
	AvatarURL    string
}

// Repository persists users and grants signup credits in a transaction.
type Repository struct {
	pool *pgxpool.Pool
}

// New creates a users repository backed by the given pool.
func New(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

// Create registers an email/password user. Password is bcrypt-hashed and the
// user receives 50 free signup credits in an atomic transaction.
func (r *Repository) Create(ctx context.Context, email, password, fullName string) (*User, error) {
	if err := validateEmail(email); err != nil {
		return nil, err
	}
	if len(password) < 8 {
		return nil, errors.New("password must be at least 8 characters")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, fmt.Errorf("hash password: %w", err)
	}

	u := &User{Email: email, FullName: fullName, PasswordHash: string(hash)}
	err = pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx,
			`INSERT INTO users (email, password_hash, full_name) VALUES ($1,$2,$3) RETURNING id`,
			email, hash, fullName).Scan(&u.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO user_credits (user_id, balance) VALUES ($1, 50)`, u.ID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx,
			`INSERT INTO credit_ledger (user_id, amount, reason) VALUES ($1, 50, 'SIGNUP_BONUS')`, u.ID)
		return err
	})
	if err != nil {
		return nil, mapPgErr(err)
	}
	return u, nil
}

// CreateGoogleUser registers a user from Google OAuth payload, granting the
// same 50-credit signup bonus.
func (r *Repository) CreateGoogleUser(ctx context.Context, email, googleID, fullName string) (*User, error) {
	u := &User{Email: email, GoogleID: googleID, FullName: fullName}
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx,
			`INSERT INTO users (email, google_id, full_name) VALUES ($1,$2,$3) RETURNING id`,
			email, googleID, fullName).Scan(&u.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO user_credits (user_id, balance) VALUES ($1, 50)`, u.ID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx,
			`INSERT INTO credit_ledger (user_id, amount, reason) VALUES ($1, 50, 'SIGNUP_BONUS')`, u.ID)
		return err
	})
	if err != nil {
		return nil, mapPgErr(err)
	}
	return u, nil
}

// FindByEmail fetches a user by email (password_login / reset flow).
func (r *Repository) FindByEmail(ctx context.Context, email string) (*User, error) {
	u := &User{}
	err := r.pool.QueryRow(ctx,
		`SELECT id, email, COALESCE(password_hash,''), COALESCE(google_id,''), COALESCE(full_name,'')
		 FROM users WHERE email = $1`, email).
		Scan(&u.ID, &u.Email, &u.PasswordHash, &u.GoogleID, &u.FullName)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find user by email: %w", err)
	}
	return u, nil
}

// FindByGoogleID fetches a user by their Google subject ID.
func (r *Repository) FindByGoogleID(ctx context.Context, googleID string) (*User, error) {
	u := &User{}
	err := r.pool.QueryRow(ctx,
		`SELECT id, email, COALESCE(password_hash,''), google_id, COALESCE(full_name,'')
		 FROM users WHERE google_id = $1`, googleID).
		Scan(&u.ID, &u.Email, &u.PasswordHash, &u.GoogleID, &u.FullName)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find user by google id: %w", err)
	}
	return u, nil
}

// VerifyPassword returns the user when email+password match.
func (r *Repository) VerifyPassword(ctx context.Context, email, password string) (*User, error) {
	u, err := r.FindByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, ErrInvalidCredentials
		}
		return nil, err
	}
	if u.PasswordHash == "" {
		return nil, ErrInvalidCredentials
	}
	if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)); err != nil {
		return nil, ErrInvalidCredentials
	}
	return u, nil
}

// GetCredits returns the user's current credit balance.
func (r *Repository) GetCredits(ctx context.Context, userID string) (int, error) {
	var balance int
	err := r.pool.QueryRow(ctx,
		`SELECT balance FROM user_credits WHERE user_id = $1`, userID).Scan(&balance)
	if err != nil {
		return 0, fmt.Errorf("get credits: %w", err)
	}
	return balance, nil
}

// CreatePasswordReset stores a single-use reset token (SHA-256 hashed) with a
// 1-hour expiry. The plaintext token is returned for the email-delivery layer.
func (r *Repository) CreatePasswordReset(ctx context.Context, userID string) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate reset token: %w", err)
	}
	token := hex.EncodeToString(raw)
	sum := sha256.Sum256([]byte(token))

	_, err := r.pool.Exec(ctx,
		`INSERT INTO password_resets (user_id, token_hash, expires_at)
		 VALUES ($1, $2, $3)`, userID, hex.EncodeToString(sum[:]), time.Now().Add(time.Hour))
	if err != nil {
		return "", fmt.Errorf("store reset token: %w", err)
	}
	return token, nil
}

func validateEmail(email string) error {
	if email == "" || len(email) > 255 || !contains(email, "@") {
		return errors.New("invalid email")
	}
	return nil
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func mapPgErr(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ErrEmailTaken
	}
	return err
}