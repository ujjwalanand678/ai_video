// Package webhook provides a retrying HTTP sender used by workers to notify
// the API Gateway when a generation job completes (Phase 3).
package webhook

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"time"
)

// Payload is the worker→gateway completion notification.
type Payload struct {
	JobID        string `json:"job_id"`
	UserID       string `json:"user_id"`
	Status       string `json:"status"`
	VideoURL     string `json:"video_url,omitempty"`
	PosterURL    string `json:"poster_url,omitempty"`
	DurationMS   int    `json:"duration_ms"`
	AspectRatio  string `json:"aspect_ratio,omitempty"`
	ProviderUsed string `json:"provider_used,omitempty"`
	ErrorMessage string `json:"error_message,omitempty"`
}

// Send posts the payload to url with up to maxAttempts tries and an
// exponential backoff between attempts. Returns nil on final success.
func Send(ctx context.Context, url string, p Payload, maxAttempts int) error {
	if maxAttempts <= 0 {
		maxAttempts = 3
	}
	body, err := json.Marshal(p)
	if err != nil {
		return fmt.Errorf("marshal webhook payload: %w", err)
	}

	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if err := post(ctx, url, body); err == nil {
			return nil
		} else {
			lastErr = err
		}
		if attempt < maxAttempts {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt*attempt) * 500 * time.Millisecond):
			}
		}
	}
	return fmt.Errorf("webhook delivery failed after %d attempts: %w", maxAttempts, lastErr)
}

func post(ctx context.Context, url string, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	mac := hmac.New(sha256.New, []byte(os.Getenv("WEBHOOK_SECRET")))
	mac.Write(body)
	req.Header.Set("X-Webhook-Signature", hex.EncodeToString(mac.Sum(nil)))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("webhook returned status %d", resp.StatusCode)
	}
	return nil
}
