package openrouter

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/stdevmac/payverge/backend/internal/llm"
)

const (
	maxRetries              = 2
	retryBaseDelay          = 250 * time.Millisecond
	retryCapDelay           = 2 * time.Second
	budgetAccountingTimeout = 5 * time.Second
)

// Generate runs doGenerate with a full-jitter retry loop and fires the observer
// exactly once on the terminal outcome (success or error).
//
// When a CallBudget is installed, the call is wrapped as:
//
//	reserve conservative max → provider call → finalize actual | release a refusal
//	                                         | charge the hold when unanswered
//
// so spend caps hold across replicas. Budget decisions never use DailyCostRollup.
func (p *Provider) Generate(ctx context.Context, req llm.GenerateRequest) (*llm.Response, error) {
	start := time.Now()

	// Privacy class is mandatory and fail-closed before any reservation or network.
	if err := llm.ApplyFeaturePrivacy(&req); err != nil {
		return nil, err
	}
	if err := req.ValidatePrivacy(); err != nil {
		return nil, err
	}

	var reservationID string
	if p.budget != nil {
		id, applied, rerr := p.budget.ReserveForRequest(ctx, req)
		if rerr != nil {
			// Surface budget / unpriced failures before any provider spend.
			if p.observer != nil {
				ci := llm.CallInfo{
					Feature:    req.Feature,
					Model:      req.Model,
					Latency:    time.Since(start),
					Err:        rerr,
					BusinessID: req.BusinessID,
				}
				llm.AnnotateCost(&ci, 0)
				p.observer(ci)
			}
			return nil, rerr
		}
		if applied {
			reservationID = id
		}
	}

	resp, err := p.generateWithRetry(ctx, req)

	if reservationID != "" && p.budget != nil {
		// Provider outcome accounting must outlive a request deadline that fires
		// just as the upstream response arrives. Preserve trace/value context, but
		// detach cancellation and impose a short independent bound so a stuck DB
		// can never hold the request goroutine indefinitely.
		accountingCtx, cancelAccounting := budgetAccountingContext(ctx)
		defer cancelAccounting()
		if err != nil {
			settle := p.budget.ReleaseRequest
			var unanswered unansweredError
			if errors.As(err, &unanswered) {
				settle = p.budget.ChargeUnanswered
			}
			if relErr := settle(accountingCtx, reservationID); relErr != nil {
				slog.Warn("llm_budget_release_failed",
					"reservation_id", reservationID,
					"error", relErr.Error(),
				)
			}
		} else {
			if finErr := p.budget.FinalizeRequest(accountingCtx, reservationID, resp, req.Model); finErr != nil {
				slog.Error("llm_budget_finalize_failed",
					"reservation_id", reservationID,
					"error", finErr.Error(),
				)
				// Provider spend already happened. Never report success when its
				// durable accounting failed; the stale-reservation reconciler keeps
				// the conservative hold fail-closed until it can finalize it.
				err = finErr
			}
		}
	}

	if p.observer != nil {
		ci := llm.CallInfo{
			Feature: req.Feature,
			Model:   req.Model,
			Latency: time.Since(start),
			Err:     err,
		}
		if resp != nil {
			ci.ServedModel = resp.Model
			ci.InputTokens = resp.Usage.PromptTokens
			ci.OutputTokens = resp.Usage.CompletionTokens
		}
		ci.BusinessID = req.BusinessID
		cached := 0
		if resp != nil {
			cached = resp.Usage.CachedTokens
		}
		llm.AnnotateCost(&ci, cached)
		p.observer(ci)
	}
	return resp, err
}

func budgetAccountingContext(requestCtx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(requestCtx), budgetAccountingTimeout)
}

// generateWithRetry runs doGenerate with the full-jitter retry loop. Its error
// is an unansweredError if any attempt was: a refused retry does not undo what
// the provider may bill for the first one.
func (p *Provider) generateWithRetry(ctx context.Context, req llm.GenerateRequest) (*llm.Response, error) {
	var resp *llm.Response
	var err error
	unanswered := false
	for attempt := 0; ; attempt++ {
		resp, err = p.doGenerate(ctx, req)
		if err == nil {
			return resp, nil
		}
		var marked unansweredError
		if errors.As(err, &marked) {
			unanswered = true
		} else if unanswered {
			err = unansweredError{err}
		}
		if p.compat && outputLimitTooHigh(err) && req.MaxTokens/2 >= minCompatOutputTokens {
			// Refused before any work was done: ask for less, at no retry cost.
			req.MaxTokens /= 2
			attempt--
			continue
		}
		if attempt >= maxRetries || !isRetryable(err) {
			return nil, err
		}
		if serr := p.sleep(ctx, p.backoff(attempt)); serr != nil {
			return nil, err
		}
	}
}

// minCompatOutputTokens is the smallest output limit generateWithRetry falls
// back to on an OpenAI-compatible endpoint.
const minCompatOutputTokens = 4096

// outputLimitTooHigh reports a 400 that refuses max_tokens as larger than the
// model allows. Menu import asks for 32768 output tokens; gpt-4o-mini, for
// example, allows 16384.
func outputLimitTooHigh(err error) bool {
	var apiErr *llm.APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusBadRequest {
		return false
	}
	msg := strings.ToLower(apiErr.Message)
	return (strings.Contains(msg, "max_tokens") || strings.Contains(msg, "completion tokens")) &&
		!strings.Contains(msg, "not supported")
}

// isRetryable reports whether err is a transient class worth retrying. A
// request that ran into its deadline is not: sending it again takes as long,
// and the provider may bill each attempt.
func isRetryable(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return false
	}
	if errors.Is(err, llm.ErrRateLimited) {
		return true
	}
	if !errors.Is(err, llm.ErrUpstream) {
		return false
	}
	var apiErr *llm.APIError
	if errors.As(err, &apiErr) {
		return apiErr.Status >= 500
	}
	return true
}

// backoff returns the full-jitter delay for the given zero-based attempt.
func (p *Provider) backoff(attempt int) time.Duration {
	ceiling := retryBaseDelay << attempt
	if ceiling > retryCapDelay || ceiling <= 0 {
		ceiling = retryCapDelay
	}
	return time.Duration(p.randFloat() * float64(ceiling))
}

// ctxSleep is the production sleeper: it waits d or returns ctx.Err() early.
func ctxSleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
