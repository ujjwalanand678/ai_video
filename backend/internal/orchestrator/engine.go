// Package orchestrator selects eligible AI video adapters, enforces
// AI_BILLING_MODE=FREE_ONLY, executes safe automatic fallback, and records
// every attempt and switch event for auditability and cross-model continuity.
package orchestrator

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ujjwalanand678/ai_video/backend/internal/adapters"
)

// AttemptRecord captures one provider execution attempt.
type AttemptRecord struct {
	AttemptNumber int                 `json:"attempt_number"`
	ProviderID    string              `json:"provider_id"`
	ModelID       string              `json:"model_id"`
	Status        string              `json:"status"` // COMPLETED, FAILED
	ErrorClass    adapters.ErrorClass `json:"error_class,omitempty"`
	ErrorMessage  string              `json:"error_message,omitempty"`
	CostUSD       float64             `json:"actual_cost_usd"`
	StartedAt     time.Time           `json:"started_at"`
	FinishedAt    time.Time           `json:"finished_at"`
}

// SwitchRecord captures a fallback or manual model switch decision.
type SwitchRecord struct {
	FromProvider string              `json:"from_provider"`
	FromModel    string              `json:"from_model"`
	ToProvider   string              `json:"to_provider"`
	ToModel      string              `json:"to_model"`
	Reason       string              `json:"reason"`
	ErrorClass   adapters.ErrorClass `json:"error_class,omitempty"`
	Automatic    bool                `json:"automatic"`
	CreatedAt    time.Time           `json:"created_at"`
}

// ExecutionInput specifies a generation request routed through the orchestrator.
type ExecutionInput struct {
	Request           adapters.GenerationRequest
	PreferredModel    string
	AutoSwitch        bool
	AllowPaidOverride bool // double-lock: ignored when AI_BILLING_MODE=FREE_ONLY; required in ALLOW_PAID mode
	MaxAttempts       int
	KeyLookup         adapters.KeyStateLookup
	KeyResolver       func(ctx context.Context, userID, providerKeyID string) string
}

// ExecutionOutput summarizes the final winning attempt plus full audit trail.
type ExecutionOutput struct {
	Result       *adapters.GenerationResult
	SelectedID   string
	ProviderID   string
	Attempts     []AttemptRecord
	Switches     []SwitchRecord
	FallbackUsed bool
}

// Engine orchestrates capability checking, FREE_ONLY enforcement, and fallback.
type Engine struct {
	registry *adapters.Registry
}

// New builds an orchestration Engine over the given Registry.
func New(registry *adapters.Registry) *Engine {
	return &Engine{registry: registry}
}

// SelectCandidates orders eligible adapters for op under the active billing mode.
// Paid-only and retired adapters are strictly excluded in FREE_ONLY mode.
func (e *Engine) SelectCandidates(ctx context.Context, req ExecutionInput) ([]adapters.ModelAdapter, error) {
	op := req.Request.Operation
	preferred := strings.TrimSpace(req.PreferredModel)

	var preferredAdapter adapters.ModelAdapter
	if preferred != "" {
		a, ok := e.registry.Get(preferred)
		if !ok {
			return nil, adapters.NewProviderError(adapters.ErrClassInvalidInput, fmt.Sprintf("unknown model %q", preferred), nil)
		}
		if a.Metadata().Retired {
			return nil, adapters.NewProviderError(adapters.ErrClassRetired, a.Metadata().ConfigNote, nil)
		}
		if !e.registry.IsAllowedByBilling(a) {
			if !req.AutoSwitch {
				return nil, adapters.NewProviderError(adapters.ErrClassPaidRequired,
					fmt.Sprintf("%s is disabled in %s mode: %s", a.Metadata().DisplayName, e.registry.BillingMode(), a.Metadata().ConfigNote), nil)
			}
			// AutoSwitch may find an eligible free alternative below — never a paid one.
		} else if a.Metadata().BillingTier == adapters.BillingPaidOnly && !req.AllowPaidOverride {
			// Double-lock: even when AI_BILLING_MODE=ALLOW_PAID, paid models
			// require explicit per-request AllowPaidOverride=true authorization.
			if !req.AutoSwitch {
				return nil, adapters.NewProviderError(adapters.ErrClassPaidRequired,
					fmt.Sprintf("%s requires explicit paid authorization (allow_paid_override=true)", a.Metadata().DisplayName), nil)
			}
		} else if a.Capabilities().Supports(op) {
			preferredAdapter = a
		} else if !req.AutoSwitch {
			return nil, adapters.NewProviderError(adapters.ErrClassUnsupportedOp,
				fmt.Sprintf("%s does not support %s", a.Metadata().DisplayName, op), nil)
		}
	}

	candidates := []adapters.ModelAdapter{}
	if preferredAdapter != nil {
		candidates = append(candidates, preferredAdapter)
	}

	if req.AutoSwitch || preferred == "" {
		others := []adapters.ModelAdapter{}
		for _, a := range e.registry.All() {
			if preferredAdapter != nil && a.Metadata().ID == preferredAdapter.Metadata().ID {
				continue
			}
			if !e.registry.IsAllowedByBilling(a) {
				continue
			}
			// Never auto-select a paid provider as a fallback, even in ALLOW_PAID mode.
			if a.Metadata().BillingTier == adapters.BillingPaidOnly {
				continue
			}
			if !a.Capabilities().Supports(op) {
				continue
			}
			keyCfg := true
			if keyID := a.Metadata().RequiresKeyID; keyID != "" {
				if st, ok := req.KeyLookup[keyID]; ok {
					keyCfg = st.Configured
				} else {
					keyCfg = false
				}
			}
			avail := a.CheckAvailability(ctx, e.registry.BillingMode(), keyCfg)
			if avail.Status != adapters.StatusAvailable {
				continue
			}
			others = append(others, a)
		}
		sort.SliceStable(others, func(i, j int) bool {
			return others[i].Metadata().Priority < others[j].Metadata().Priority
		})
		candidates = append(candidates, others...)
	}

	if len(candidates) == 0 {
		return nil, adapters.NewProviderError(adapters.ErrClassNotConfigured,
			fmt.Sprintf("no eligible %s provider is available for %s", e.registry.BillingMode(), op), nil)
	}
	return candidates, nil
}

// Execute runs the generation request across eligible candidates with safe
// automatic fallback rules.
func (e *Engine) Execute(ctx context.Context, input ExecutionInput) (*ExecutionOutput, error) {
	candidates, err := e.SelectCandidates(ctx, input)
	if err != nil {
		return nil, err
	}
	maxAttempts := input.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = 3
	}
	if !input.AutoSwitch && maxAttempts > 1 {
		maxAttempts = 1
	}

	out := &ExecutionOutput{}
	var lastErr error
	attemptsRun := 0

	// If user requested a preferred model that was skipped due to billing/op
	// mismatch during AutoSwitch, record that switch explicitly.
	if input.PreferredModel != "" {
		if pref, ok := e.registry.Get(input.PreferredModel); ok && pref.Metadata().ID != candidates[0].Metadata().ID {
			errClass := adapters.ErrClassUnsupportedOp
			reason := fmt.Sprintf("preferred model does not support %s", input.Request.Operation)
			if !e.registry.IsAllowedByBilling(pref) {
				errClass = adapters.ErrClassPaidRequired
				reason = fmt.Sprintf("preferred model blocked in %s mode; switched to free alternative", e.registry.BillingMode())
			}
			out.Switches = append(out.Switches, SwitchRecord{
				FromProvider: pref.Metadata().ProviderID,
				FromModel:    pref.Metadata().ID,
				ToProvider:   candidates[0].Metadata().ProviderID,
				ToModel:      candidates[0].Metadata().ID,
				Reason:       reason,
				ErrorClass:   errClass,
				Automatic:    true,
				CreatedAt:    time.Now().UTC(),
			})
			out.FallbackUsed = true
		}
	}

	for idx, adapter := range candidates {
		if attemptsRun >= maxAttempts {
			break
		}
		meta := adapter.Metadata()
		// Hard safety invariant — never execute paid or retired providers in FREE_ONLY mode,
		// and never execute paid providers without explicit per-request approval.
		if !e.registry.IsAllowedByBilling(adapter) {
			continue
		}
		if meta.BillingTier == adapters.BillingPaidOnly && !input.AllowPaidOverride {
			continue
		}

		req := input.Request
		if meta.RequiresKeyID != "" && input.KeyResolver != nil {
			req.APIKey = input.KeyResolver(ctx, req.UserID, meta.RequiresKeyID)
		}

		attemptsRun++
		started := time.Now().UTC()
		ref, submitErr := adapter.Submit(ctx, req)
		if submitErr == nil {
			status, stErr := adapter.GetStatus(ctx, ref)
			if stErr != nil {
				submitErr = stErr
			} else if status.State == "FAILED" || status.State == "CANCELLED" {
				submitErr = fmt.Errorf("%s", status.ErrorMessage)
			}
		}

		var res *adapters.GenerationResult
		if submitErr == nil {
			res, submitErr = adapter.GetResult(ctx, ref)
		}

		finished := time.Now().UTC()
		if submitErr == nil && res != nil {
			out.Attempts = append(out.Attempts, AttemptRecord{
				AttemptNumber: attemptsRun,
				ProviderID:    meta.ProviderID,
				ModelID:       meta.ID,
				Status:        "COMPLETED",
				CostUSD:       res.CostUSD,
				StartedAt:     started,
				FinishedAt:    finished,
			})
			out.Result = res
			out.SelectedID = meta.ID
			out.ProviderID = meta.ProviderID
			return out, nil
		}

		errClass := adapters.ClassifyError(submitErr)
		out.Attempts = append(out.Attempts, AttemptRecord{
			AttemptNumber: attemptsRun,
			ProviderID:    meta.ProviderID,
			ModelID:       meta.ID,
			Status:        "FAILED",
			ErrorClass:    errClass,
			ErrorMessage:  submitErr.Error(),
			StartedAt:     started,
			FinishedAt:    finished,
		})
		lastErr = submitErr

		// Stop immediately on non-fallback errors (invalid input, moderation, rate limit).
		if !input.AutoSwitch || !adapters.IsFallbackEligible(errClass) {
			break
		}
		if idx+1 < len(candidates) && attemptsRun < maxAttempts {
			nextMeta := candidates[idx+1].Metadata()
			out.Switches = append(out.Switches, SwitchRecord{
				FromProvider: meta.ProviderID,
				FromModel:    meta.ID,
				ToProvider:   nextMeta.ProviderID,
				ToModel:      nextMeta.ID,
				Reason:       fmt.Sprintf("automatic fallback after %s", errClass),
				ErrorClass:   errClass,
				Automatic:    true,
				CreatedAt:    time.Now().UTC(),
			})
			out.FallbackUsed = true
		}
	}

	return out, lastErr
}
