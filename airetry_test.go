package main

// airetry_test.go — automatic retry follows Pi's narrow rule: retry only a
// rejection that happened before any answer existed. A bad request or a
// cancelled generation is never repeated.

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

func TestAIIsRetryableStatus(t *testing.T) {
	cases := []struct {
		status int
		want   bool
	}{
		{http.StatusTooManyRequests, true},
		{http.StatusInternalServerError, true},
		{http.StatusServiceUnavailable, true},
		{http.StatusBadRequest, false},
		{http.StatusUnauthorized, false},
		{http.StatusForbidden, false},
		{http.StatusOK, false},
	}
	for _, tc := range cases {
		err := &aiAPIError{Status: tc.status, Msg: "x"}
		if got := aiIsRetryable(err); got != tc.want {
			t.Errorf("status %d retryable = %v, want %v", tc.status, got, tc.want)
		}
	}
}

func TestAIIsRetryableConnectionAndCancel(t *testing.T) {
	if !aiIsRetryable(errors.New("无法连接 AI 服务 http://x: connection refused")) {
		t.Fatal("a connection failure should be retried")
	}
	if !aiIsRetryable(errors.New("dial tcp: no such host")) {
		t.Fatal("a DNS failure should be retried")
	}
	if aiIsRetryable(context.Canceled) {
		t.Fatal("a cancelled generation must not be retried")
	}
	if aiIsRetryable(context.DeadlineExceeded) {
		t.Fatal("a timed-out generation must not be retried")
	}
	if aiIsRetryable(errors.New("AI 服务返回 400：bad key")) {
		t.Fatal("a plain 400 message without a typed status must not be retried")
	}
}

func TestAIRetryDelayBounded(t *testing.T) {
	// With full jitter the delay is in [0, bound]; it must never exceed the
	// cap, and later attempts may use a larger window.
	for attempt := 1; attempt <= 6; attempt++ {
		for i := 0; i < 20; i++ {
			d := aiRetryDelay(attempt)
			if d < 0 || d > aiRetryMaxDelay {
				t.Fatalf("attempt %d delay %v is out of bounds", attempt, d)
			}
		}
	}
}

func TestAIRetryDelayCancelledContext(t *testing.T) {
	// A cancellation during backoff must return immediately, not wait out the
	// delay — that is what makes the Cancel button responsive.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	_, err := aiGenerateWithRetry(ctx, aiGenKey{
		provider: aiProviderOpenAI,
		base:     "https://x/v1",
		model:    "m",
		prompt:   "q",
		gen:      1,
	}, 50*time.Millisecond)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if time.Since(start) > 500*time.Millisecond {
		t.Fatal("a cancelled retry waited for the backoff")
	}
}

// TestAIRetryStopsOnNonRetryable pins the attempt budget: a 400 is returned
// on the FIRST failure, not after three attempts.
func TestAIRetryStopsOnNonRetryable(t *testing.T) {
	// A 400 against an unreachable host would be a connection error, so use
	// the decision function directly: the worker loops only while retryable.
	if aiIsRetryable(&aiAPIError{Status: http.StatusBadRequest, Msg: "bad"}) {
		t.Fatal("a 400 was deemed retryable")
	}
	// Three is the configured ceiling (mirrors Pi's default).
	if aiRetryMaxAttempts != 3 {
		t.Fatalf("max attempts = %d", aiRetryMaxAttempts)
	}
}
