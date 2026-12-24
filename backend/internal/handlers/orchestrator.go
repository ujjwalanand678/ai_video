package handlers

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/ujjwalanand678/ai_video/backend/internal/adapters"
	"github.com/ujjwalanand678/ai_video/backend/internal/database"
	"github.com/ujjwalanand678/ai_video/backend/internal/queue"
	"github.com/ujjwalanand678/ai_video/backend/internal/services"
)

// OrchestratorHandler exposes the capability registry, billing mode,
// preferences, provider usage, operational status, and generation switching history.
type OrchestratorHandler struct {
	db       *database.DB
	rdb      *queue.Redis
	registry *adapters.Registry
	pkSvc    *services.ProviderKeyService
}

// NewOrchestratorHandler builds the handler.
func NewOrchestratorHandler(db *database.DB, registry *adapters.Registry, pkSvc *services.ProviderKeyService, rdb *queue.Redis) *OrchestratorHandler {
	return &OrchestratorHandler{db: db, rdb: rdb, registry: registry, pkSvc: pkSvc}
}

// ListModels returns the standardized capability registry and live availability
// status under the active AI_BILLING_MODE.
func (h *OrchestratorHandler) ListModels(c *gin.Context) {
	keys := adapters.KeyStateLookup{}
	if h.pkSvc != nil {
		if list, err := h.pkSvc.List(c.Request.Context(), userID(c)); err == nil {
			for _, it := range list {
				keys[it.Provider] = struct {
					Configured bool
					Source     string
					Hint       string
				}{
					Configured: it.Configured,
					Source:     it.Source,
					Hint:       it.Hint,
				}
			}
		}
	}
	entries := h.registry.ListCatalog(c.Request.Context(), keys)
	c.JSON(http.StatusOK, gin.H{
		"billing_mode": h.registry.BillingMode(),
		"free_only":    h.registry.IsFreeOnly(),
		"models":       entries,
	})
}

// GenerationHistory returns provider attempts and model switches for a generation.
func (h *OrchestratorHandler) GenerationHistory(c *gin.Context) {
	if h.db == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
		return
	}
	uid := userID(c)
	genID := c.Param("generation_id")
	ctx := c.Request.Context()

	type attemptItem struct {
		ID            string     `json:"id"`
		AttemptNumber int        `json:"attempt_number"`
		ProviderID    string     `json:"provider_id"`
		ModelID       string     `json:"model_id"`
		Status        string     `json:"status"`
		ErrorClass    string     `json:"error_class,omitempty"`
		ErrorMessage  string     `json:"error_message,omitempty"`
		ActualCostUSD float64    `json:"actual_cost_usd"`
		StartedAt     time.Time  `json:"started_at"`
		FinishedAt    *time.Time `json:"finished_at,omitempty"`
	}
	attempts := []attemptItem{}
	aRows, err := h.db.Pool.Query(ctx, `
		SELECT id::text, attempt_number, provider_id, model_id, status, error_class, error_message, actual_cost_usd, started_at, finished_at
		FROM generation_attempts
		WHERE (generation_id::text = $1 OR job_id::text = $1) AND user_id = $2
		ORDER BY attempt_number ASC, started_at ASC`, genID, uid)
	if err == nil {
		defer aRows.Close()
		for aRows.Next() {
			var it attemptItem
			if scanErr := aRows.Scan(&it.ID, &it.AttemptNumber, &it.ProviderID, &it.ModelID, &it.Status, &it.ErrorClass, &it.ErrorMessage, &it.ActualCostUSD, &it.StartedAt, &it.FinishedAt); scanErr == nil {
				attempts = append(attempts, it)
			}
		}
	}

	type switchItem struct {
		ID           string    `json:"id"`
		FromProvider string    `json:"from_provider"`
		FromModel    string    `json:"from_model"`
		ToProvider   string    `json:"to_provider"`
		ToModel      string    `json:"to_model"`
		Reason       string    `json:"reason"`
		ErrorClass   string    `json:"error_class,omitempty"`
		Automatic    bool      `json:"automatic"`
		CreatedAt    time.Time `json:"created_at"`
	}
	switches := []switchItem{}
	sRows, err := h.db.Pool.Query(ctx, `
		SELECT id::text, from_provider, from_model, to_provider, to_model, reason, error_class, automatic, created_at
		FROM model_switches
		WHERE (generation_id::text = $1 OR job_id::text = $1) AND user_id = $2
		ORDER BY created_at ASC`, genID, uid)
	if err == nil {
		defer sRows.Close()
		for sRows.Next() {
			var it switchItem
			if scanErr := sRows.Scan(&it.ID, &it.FromProvider, &it.FromModel, &it.ToProvider, &it.ToModel, &it.Reason, &it.ErrorClass, &it.Automatic, &it.CreatedAt); scanErr == nil {
				switches = append(switches, it)
			}
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"generation_id": genID,
		"attempts":      attempts,
		"switches":      switches,
	})
}

// GetPreferences returns the caller's orchestration preferences.
func (h *OrchestratorHandler) GetPreferences(c *gin.Context) {
	uid := userID(c)
	out := gin.H{
		"auto_switch_enabled":  true,
		"preferred_model_id":   "local-ffmpeg/zoompan-v1",
		"default_resolution":   "720p",
		"default_aspect_ratio": "16:9",
		"default_duration_sec": 5,
	}
	if h.db == nil {
		c.JSON(http.StatusOK, out)
		return
	}
	var autoSwitch bool
	var prefModel, res, aspect string
	var dur int
	err := h.db.Pool.QueryRow(c.Request.Context(), `
		SELECT auto_switch_enabled, preferred_model_id, default_resolution, default_aspect_ratio, default_duration_sec
		FROM user_preferences WHERE user_id = $1`, uid).
		Scan(&autoSwitch, &prefModel, &res, &aspect, &dur)
	if err == nil {
		out["auto_switch_enabled"] = autoSwitch
		out["preferred_model_id"] = prefModel
		out["default_resolution"] = res
		out["default_aspect_ratio"] = aspect
		out["default_duration_sec"] = dur
	}
	c.JSON(http.StatusOK, out)
}

// UpdatePreferences persists the caller's orchestration preferences.
func (h *OrchestratorHandler) UpdatePreferences(c *gin.Context) {
	if h.db == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
		return
	}
	var body struct {
		AutoSwitchEnabled  *bool  `json:"auto_switch_enabled"`
		PreferredModelID   string `json:"preferred_model_id"`
		DefaultResolution  string `json:"default_resolution"`
		DefaultAspectRatio string `json:"default_aspect_ratio"`
		DefaultDurationSec int    `json:"default_duration_sec"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	autoSwitch := true
	if body.AutoSwitchEnabled != nil {
		autoSwitch = *body.AutoSwitchEnabled
	}
	if body.PreferredModelID == "" {
		body.PreferredModelID = "local-ffmpeg/zoompan-v1"
	}
	if body.DefaultResolution != "480p" && body.DefaultResolution != "720p" && body.DefaultResolution != "1080p" {
		body.DefaultResolution = "720p"
	}
	if body.DefaultAspectRatio != "16:9" && body.DefaultAspectRatio != "9:16" && body.DefaultAspectRatio != "1:1" {
		body.DefaultAspectRatio = "16:9"
	}
	if body.DefaultDurationSec <= 0 {
		body.DefaultDurationSec = 5
	}

	_, err := h.db.Pool.Exec(c.Request.Context(), `
		INSERT INTO user_preferences (user_id, auto_switch_enabled, preferred_model_id, default_resolution, default_aspect_ratio, default_duration_sec, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, CURRENT_TIMESTAMP)
		ON CONFLICT (user_id) DO UPDATE SET
			auto_switch_enabled = EXCLUDED.auto_switch_enabled,
			preferred_model_id = EXCLUDED.preferred_model_id,
			default_resolution = EXCLUDED.default_resolution,
			default_aspect_ratio = EXCLUDED.default_aspect_ratio,
			default_duration_sec = EXCLUDED.default_duration_sec,
			updated_at = CURRENT_TIMESTAMP`,
		userID(c), autoSwitch, body.PreferredModelID, body.DefaultResolution, body.DefaultAspectRatio, body.DefaultDurationSec,
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save preferences"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"auto_switch_enabled":  autoSwitch,
		"preferred_model_id":   body.PreferredModelID,
		"default_resolution":   body.DefaultResolution,
		"default_aspect_ratio": body.DefaultAspectRatio,
		"default_duration_sec": body.DefaultDurationSec,
	})
}

// ProviderUsage returns daily usage counts per provider and model.
func (h *OrchestratorHandler) ProviderUsage(c *gin.Context) {
	if h.db == nil {
		c.JSON(http.StatusOK, gin.H{"usage": []any{}})
		return
	}
	type usageRow struct {
		ProviderID       string  `json:"provider_id"`
		ModelID          string  `json:"model_id"`
		UsageDate        string  `json:"usage_date"`
		RequestsCount    int     `json:"requests_count"`
		SuccessCount     int     `json:"success_count"`
		FailureCount     int     `json:"failure_count"`
		EstimatedCostUSD float64 `json:"estimated_cost_usd"`
	}
	out := []usageRow{}
	rows, err := h.db.Pool.Query(c.Request.Context(), `
		SELECT provider_id, model_id, usage_date::text, requests_count, success_count, failure_count, estimated_cost_usd
		FROM provider_usage WHERE user_id = $1
		ORDER BY usage_date DESC, requests_count DESC LIMIT 50`, userID(c))
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var r usageRow
			if scanErr := rows.Scan(&r.ProviderID, &r.ModelID, &r.UsageDate, &r.RequestsCount, &r.SuccessCount, &r.FailureCount, &r.EstimatedCostUSD); scanErr == nil {
				out = append(out, r)
			}
		}
	}
	c.JSON(http.StatusOK, gin.H{"usage": out})
}

// Status returns live non-secret orchestrator health, model availability counts,
// Postgres job totals by state, and Redis Stream queue depth/pending counts.
func (h *OrchestratorHandler) Status(c *gin.Context) {
	ctx := c.Request.Context()
	keys := adapters.KeyStateLookup{}
	if h.pkSvc != nil {
		if list, err := h.pkSvc.List(ctx, userID(c)); err == nil {
			for _, it := range list {
				keys[it.Provider] = struct {
					Configured bool
					Source     string
					Hint       string
				}{Configured: it.Configured, Source: it.Source, Hint: it.Hint}
			}
		}
	}
	entries := h.registry.ListCatalog(ctx, keys)
	modelCounts := map[string]int{
		"total":     len(entries),
		"available": 0,
		"paid":      0,
		"retired":   0,
		"unconfig":  0,
	}
	for _, e := range entries {
		switch {
		case e.Metadata.Retired:
			modelCounts["retired"]++
		case e.Availability.Status == adapters.StatusAvailable:
			modelCounts["available"]++
		case e.Availability.Status == adapters.StatusPaidAccessRequired:
			modelCounts["paid"]++
		default:
			modelCounts["unconfig"]++
		}
	}

	jobCounts := map[string]int64{}
	if h.db != nil {
		rows, err := h.db.Pool.Query(ctx, `SELECT status::text, COUNT(*) FROM jobs GROUP BY status`)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var st string
				var cnt int64
				if scanErr := rows.Scan(&st, &cnt); scanErr == nil {
					jobCounts[st] = cnt
				}
			}
		}
	}

	queues := gin.H{
		"video_jobs_stream_len":     int64(0),
		"video_jobs_stream_pending": int64(0),
		"media_jobs_stream_len":     int64(0),
		"legacy_video_list_len":     int64(0),
	}
	if h.rdb != nil {
		if n, err := h.rdb.StreamLen(ctx, queue.VideoJobsStream); err == nil {
			queues["video_jobs_stream_len"] = n
		}
		if n, err := h.rdb.StreamPendingCount(ctx, queue.VideoJobsStream, queue.VideoGroupName); err == nil {
			queues["video_jobs_stream_pending"] = n
		}
		if n, err := h.rdb.StreamLen(ctx, queue.MediaJobsKey); err == nil {
			queues["media_jobs_stream_len"] = n
		}
		if n, err := h.rdb.QueueLen(ctx, queue.VideoJobsKey); err == nil {
			queues["legacy_video_list_len"] = n
		}
	}

	var failedWebhooks int64
	if h.db != nil {
		_ = h.db.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM failed_webhooks`).Scan(&failedWebhooks)
	}

	c.JSON(http.StatusOK, gin.H{
		"billing_mode":    h.registry.BillingMode(),
		"free_only":       h.registry.IsFreeOnly(),
		"models":          modelCounts,
		"jobs":            jobCounts,
		"queues":          queues,
		"failed_webhooks": failedWebhooks,
		"checked_at":      time.Now().UTC().Format(time.RFC3339),
	})
}
