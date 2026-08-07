package handlers

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/ujjwalanand678/ai_video/backend/internal/services"
)

// BillingWebhookHandler verifies and applies Stripe/Razorpay payment events.
type BillingWebhookHandler struct {
	payments       *services.PaymentService
	stripeSecret   string
	razorpaySecret string
}

// NewBillingWebhookHandler builds the webhook handler.
func NewBillingWebhookHandler(payments *services.PaymentService, stripeSecret, razorpaySecret string) *BillingWebhookHandler {
	return &BillingWebhookHandler{payments: payments, stripeSecret: stripeSecret, razorpaySecret: razorpaySecret}
}

// StripeWebhookHandler receives provider-signed events. No JWT: the signature
// header is the authentication.
func (h *BillingWebhookHandler) StripeWebhookHandler(c *gin.Context) {
	if h.stripeSecret == "" {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "stripe webhook not configured"})
		return
	}
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "read body"})
		return
	}
	sig := c.GetHeader("Stripe-Signature")
	if !verifyStripeSignature([]byte(body), sig, h.stripeSecret) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid signature"})
		return
	}

	var ev struct {
		Type string `json:"type"`
		Data struct {
			Object struct {
				ID                 string            `json:"id"`
				ClientReferenceID  string            `json:"client_reference_id"`
				Customer           string            `json:"customer"`
				Subscription       string            `json:"subscription"`
				Metadata           map[string]string `json:"metadata"`
			} `json:"object"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &ev); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid payload"})
		return
	}
	if ev.Type != "checkout.session.completed" {
		c.JSON(http.StatusOK, gin.H{"status": "ignored"})
		return
	}

	obj := ev.Data.Object
	if obj.Metadata == nil {
		obj.Metadata = map[string]string{}
	}
	credits, ok := services.CreditsForPackage(obj.Metadata["package_id"])
	if !ok {
		// Direct credits metadata (product_data.metadata[credits] not passed on
		// the session), so fall back when the package lookup fails.
		c.JSON(http.StatusOK, gin.H{"status": "ignored", "reason": "unknown package"})
		return
	}
	tier := obj.Metadata["tier"]
	if obj.Subscription != "" {
		tier = "premium"
	}

	err = h.payments.ApplyTopUp(c.Request.Context(), obj.ClientReferenceID, credits, "stripe", "stripe:"+obj.ID, obj.Customer, tier)
	if errors.Is(err, services.ErrDuplicateWebhook) {
		c.JSON(http.StatusOK, gin.H{"status": "duplicate"})
		return
	}
	if err != nil {
		log.Printf("[billing webhook] stripe processing failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to process webhook"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "processed"})
}

// RazorpayWebhookHandler verifies X-Razorpay-Signature (HMAC-SHA256 of the raw
// body) and applies payment.captured events.
func (h *BillingWebhookHandler) RazorpayWebhookHandler(c *gin.Context) {
	if h.razorpaySecret == "" {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "razorpay webhook not configured"})
		return
	}
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "read body"})
		return
	}
	if !verifyHMAC([]byte(body), c.GetHeader("X-Razorpay-Signature"), h.razorpaySecret) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid signature"})
		return
	}

	var ev struct {
		Event string `json:"event"`
		Payload struct {
			Payment struct {
				Entity struct {
					ID    string `json:"id"`
					Notes map[string]string `json:"notes"`
				} `json:"entity"`
			} `json:"payment"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(body, &ev); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid payload"})
		return
	}
	if ev.Event != "payment.captured" {
		c.JSON(http.StatusOK, gin.H{"status": "ignored"})
		return
	}

	notes := ev.Payload.Payment.Entity.Notes
	if notes == nil {
		notes = map[string]string{}
	}
	credits, ok := services.CreditsForPackage(notes["package_id"])
	if !ok {
		c.JSON(http.StatusOK, gin.H{"status": "ignored", "reason": "unknown package"})
		return
	}
	err = h.payments.ApplyTopUp(c.Request.Context(), notes["user_id"], credits, "razorpay", "razorpay:"+ev.Payload.Payment.Entity.ID, "", "")
	if errors.Is(err, services.ErrDuplicateWebhook) {
		c.JSON(http.StatusOK, gin.H{"status": "duplicate"})
		return
	}
	if err != nil {
		log.Printf("[billing webhook] razorpay processing failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to process webhook"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "processed"})
}

// verifyStripeSignature implements Stripe's v1 scheme: the header is
// "t=<unix_ts>,v1=<hex-hmac>" where the HMAC-SHA256 is computed over the
// string "<ts>.<raw-body>" using the webhook secret, with a 5-minute
// timestamp tolerance.
func verifyStripeSignature(body []byte, header, secret string) bool {
	if header == "" || secret == "" {
		return false
	}
	var ts int64
	var sig string
	for _, part := range strings.Split(header, ",") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		switch kv[0] {
		case "t":
			ts, _ = strconv.ParseInt(kv[1], 10, 64)
		case "v1":
			sig = kv[1]
		}
	}
	if ts == 0 || sig == "" {
		return false
	}
	if delta := time.Since(time.Unix(ts, 0)); delta > 5*time.Minute || delta < -5*time.Minute {
		return false
	}
	want := hmacSHA256([]byte(secret), []byte(fmt.Sprintf("%d.%s", ts, string(body))))
	got, err := hex.DecodeString(sig)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(want, got) == 1
}

// verifyHMAC compares an expected hex-encoded HMAC-SHA256 digest in constant
// time.
func verifyHMAC(body []byte, gotHex, secret string) bool {
	if gotHex == "" || secret == "" {
		return false
	}
	want := hmacSHA256([]byte(secret), body)
	got, err := hex.DecodeString(gotHex)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(want, got) == 1
}

func hmacSHA256(key, data []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(data)
	return mac.Sum(nil)
}