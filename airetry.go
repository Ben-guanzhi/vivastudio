package main

// airetry.go — automatic retry for AI generation, following Pi's retry
// semantics (as implemented in the sibling deepseek-desktop project).
//
// The rule is deliberately narrow: retry ONLY when the provider rejected the
// request before producing any answer. A 429 or a 5xx, or a connection error
// before headers arrived, is safe to repeat. A 4xx other than 429 is a bad
// request or a bad key — repeating it just burns quota. A cancelled context
// is the user asking to stop; retrying it would be rude.
//
// This client is non-streaming, so the "partial answer already shown"
// problem that makes mid-stream retries dangerous does not arise: either the
// request produced a whole answer or it produced none.

import (
	"context"
	"errors"
	"math/rand"
	"net/http"
	"strings"
	"time"
)

// aiRetryDefaults mirror Pi's retry.* settings, scaled to a single SQL
// generation rather than a long agent loop.
const (
	aiRetryMaxAttempts = 3
	aiRetryBaseDelay   = 1 * time.Second
	aiRetryMaxDelay    = 30 * time.Second
)

// aiIsRetryable reports whether an error is worth repeating.
func aiIsRetryable(err error) bool {
	if err == nil {
		return false
	}
	// A cancelled generation is never retried: the user pressed Cancel.
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var apiErr *aiAPIError
	if errors.As(err, &apiErr) {
		return apiErr.Status == http.StatusTooManyRequests || apiErr.Status >= 500
	}
	msg := strings.ToLower(err.Error())
	// Connection failures before headers arrived: the request never reached
	// the provider, so repeating it is safe.
	return strings.Contains(msg, "无法连接") || strings.Contains(msg, "connection refused") ||
		strings.Contains(msg, "no such host") || strings.Contains(msg, "timeout")
}

// aiRetryDelay computes the delay before retry number attempt, with
// exponential backoff, full jitter and a cap. Full jitter (a uniform value in
// [0, d]) keeps several clients that hit the same rate limit from retrying in
// lockstep.
func aiRetryDelay(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	d := aiRetryBaseDelay
	for i := 1; i < attempt; i++ {
		d *= 2
		if d >= aiRetryMaxDelay {
			d = aiRetryMaxDelay
			break
		}
	}
	if d >= aiRetryMaxDelay {
		d = aiRetryMaxDelay
	}
	return time.Duration(rand.Int63n(int64(d) + 1))
}

// aiGenerateWithRetry performs one generation with up to aiRetryMaxAttempts
// attempts. The delay respects ctx, so Cancel does not wait out a backoff.
func aiGenerateWithRetry(ctx context.Context, k aiGenKey, timeout time.Duration) (aiGenerateResult, error) {
	var lastErr error
	for attempt := 0; attempt < aiRetryMaxAttempts; attempt++ {
		if attempt > 0 {
			wait := aiRetryDelay(attempt)
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return aiGenerateResult{}, ctx.Err()
			case <-timer.C:
			}
		}
		out, err := aiGenerateWith(ctx, k.provider, k.base, k.model, k.apiKey, k.prompt, timeout)
		if err == nil {
			return out, nil
		}
		lastErr = err
		if !aiIsRetryable(err) {
			return aiGenerateResult{}, err
		}
	}
	return aiGenerateResult{}, lastErr
}
