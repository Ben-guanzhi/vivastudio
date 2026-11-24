package main

// connectdiag_test.go — a connection failure must say what to DO, not just
// what broke. The classifier is engine-independent and reads the whole error
// chain, so a wrapped error is diagnosed the same as a bare one.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestDiagnoseConnectCategories(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"host", errors.New("dial tcp: lookup nosuchhost: no such host"), "host"},
		{"port", errors.New("dial tcp 127.0.0.1:5432: connectex: connection refused"), "port"},
		{"timeout", fmt.Errorf("wrapped: %w", context.DeadlineExceeded), "network"},
		{"tls", errors.New("x509: certificate signed by unknown authority"), "tls"},
		{"auth", errors.New("password authentication failed for user app"), "auth"},
		{"database", errors.New("FATAL: database nope does not exist"), "database"},
		{"proxy", errors.New("socks connect tcp: proxy refused"), "proxy"},
		{"tunnel", errors.New("ssh: authentication failed on bastion"), "tunnel"},
		{"unknown", errors.New("something entirely unexpected"), "unknown"},
	}
	for _, tc := range cases {
		got := diagnoseConnectError(tc.err, "postgres")
		if got.Category != tc.want {
			t.Errorf("%s: category = %q, want %q", tc.name, got.Category, tc.want)
		}
		if strings.TrimSpace(got.Hint) == "" {
			t.Errorf("%s: no actionable hint", tc.name)
		}
	}
}

func TestDiagnoseWrappedError(t *testing.T) {
	// A wrapper ("connect: import: ...") must not hide the cause.
	inner := errors.New("connection refused")
	wrapped := fmt.Errorf("connecting to profile: %w", inner)
	if got := diagnoseConnectError(wrapped, "mysql").Category; got != "port" {
		t.Fatalf("wrapped error category = %q, want port", got)
	}
}

func TestConnectFailureMessageKeepsOriginal(t *testing.T) {
	err := errors.New("dial tcp 10.0.0.1:5432: connectex: connection refused")
	msg := connectFailureMessage(err, "postgres")
	for _, want := range []string{"[port]", "端口", err.Error()} {
		if !strings.Contains(msg, want) {
			t.Errorf("message is missing %q:\n%s", want, msg)
		}
	}
}

func TestDiagnoseNilError(t *testing.T) {
	got := diagnoseConnectError(nil, "")
	if got.Category != "unknown" || got.Hint == "" {
		t.Fatalf("nil error = %+v", got)
	}
}
