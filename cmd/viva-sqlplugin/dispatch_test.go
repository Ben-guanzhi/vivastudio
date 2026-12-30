package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"sync"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/Ben-guanzhi/dbcore/plugindriver"
)

// scopeFor honors a caller-supplied real schema (dbcore v0.22.0 ConnRef.Schema)
// and keeps resolving "" or the connection's database label to the
// connection's default scope (catalogScope).
func TestScopeForHonorsCallerSchema(t *testing.T) {
	s := &server{
		specs: map[string]dbcore.ConnSpec{
			"pg":  {Kind: dbcore.KindPostgres, Database: "dbcore"},
			"tr":  {Kind: dbcore.KindTrino, Database: "tpch", Params: map[string]string{"schema": "tiny"}},
			"ch":  {Kind: dbcore.KindClickHouse, Database: "default"},
			"du":  {Kind: dbcore.KindDuckDB},
			"dm8": {Kind: dbcore.KindDM, Database: ""},
		},
		scopes: map[string]string{
			"pg":  catalogScope(dbcore.ConnSpec{Kind: dbcore.KindPostgres, Database: "dbcore"}),
			"tr":  catalogScope(dbcore.ConnSpec{Kind: dbcore.KindTrino, Database: "tpch", Params: map[string]string{"schema": "tiny"}}),
			"ch":  catalogScope(dbcore.ConnSpec{Kind: dbcore.KindClickHouse, Database: "default"}),
			"du":  catalogScope(dbcore.ConnSpec{Kind: dbcore.KindDuckDB}),
			"dm8": "",
		},
	}
	cases := []struct {
		connID, schema, want, why string
	}{
		{"pg", "public", "public", "a real schema is passed through verbatim"},
		{"pg", "", "", "empty schema falls back to the connection's scope"},
		{"pg", "dbcore", "", "the database label is not a schema on PG"},
		{"tr", "", "tpch.tiny", "Trino needs a catalog.schema when the caller passes nothing"},
		{"tr", "tpch.tiny", "tpch.tiny", "a real Trino scope is passed through"},
		{"ch", "", "default", "ClickHouse needs the database it opened"},
		{"du", "", "main", "DuckDB needs main"},
		{"dm8", "SYSDBA", "SYSDBA", "a real schema on DM8 is passed through"},
	}
	for _, c := range cases {
		params, _ := json.Marshal(plugindriver.ConnRef{ConnID: c.connID, Schema: c.schema})
		got := s.scopeFor(plugindriver.Request{Params: params}, c.schema)
		if got != c.want {
			t.Errorf("%s (conn %s schema %q): got %q, want %q", c.why, c.connID, c.schema, got, c.want)
		}
	}
}

// cancel dispatch cancels exactly the request named by requestId — under both
// the fynequery spelling "cancel" (dbcore abandonNotify's first attempt) and
// the kernel spelling connCancel — and a bare connId leaves siblings alone.
func TestCancelDispatchCancelsNamedRequest(t *testing.T) {
	for _, method := range []string{"cancel", plugindriver.MethodConnCancel} {
		t.Run(method, func(t *testing.T) {
			ctxA, cancelA := context.WithCancel(context.Background())
			ctxB, cancelB := context.WithCancel(context.Background())
			defer cancelB()
			s := &server{cancels: map[int64]context.CancelFunc{7: cancelA}}

			var buf bytes.Buffer
			s.handle(bufio.NewWriter(&buf), &sync.Mutex{}, plugindriver.Request{
				ID:     9,
				Method: method,
				Params: json.RawMessage(`{"connId":"c1","requestId":7}`),
			})
			if ctxA.Err() == nil {
				t.Fatalf("%s did not cancel requestId 7", method)
			}
			if ctxB.Err() != nil {
				t.Fatalf("%s cancelled a sibling request", method)
			}

			// A bare connId (old abandonNotify shape) finds no requestId 0.
			s.mu.Lock()
			s.cancels[7] = cancelB
			s.mu.Unlock()
			s.handle(bufio.NewWriter(&bytes.Buffer{}), &sync.Mutex{}, plugindriver.Request{
				ID:     10,
				Method: method,
				Params: json.RawMessage(`{"connId":"c1"}`),
			})
			if ctxB.Err() != nil {
				t.Fatalf("%s with a bare connId cancelled an unrelated in-flight request", method)
			}
		})
	}
}
