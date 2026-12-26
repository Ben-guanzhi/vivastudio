package main

// connection_fields_test.go - gates for per-engine connection dialog fields
// (docs/evolution-plan-2.md F3). Every SSL mode list is checked against the
// dbcore driver code that consumes it, and the Redis Database field is
// verified by reading back the SELECT command it sends to a socket.
//
// Status: active. Stage: F3 (2026-12-26).

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

// TestSSLModesMatchDriverContracts pins the dropdown choices against the
// exact mode mappings in dbcore's spec.go / tls.go / oracledsn files.
func TestSSLModesMatchDriverContracts(t *testing.T) {
	cases := []struct {
		engine  string
		want    []string
		certVis string // mode that shows client certs; "" = never
	}{
		{"postgres", []string{"", "disable", "prefer", "require", "verify-ca", "verify-full"}, "require"},
		{"postgresql", []string{"", "disable", "prefer", "require", "verify-ca", "verify-full"}, "verify-full"},
		// MySQL has no "prefer" named TLS config ("preferred" is the name;
		// tlsParam("prefer") returns "prefer" which go-sql-driver rejects).
		{"mysql", []string{"", "disable", "require", "verify-ca", "verify-full"}, "require"},
		{"mariadb", []string{"", "disable", "require", "verify-ca", "verify-full"}, "require"},
		{"mssql", []string{"", "disable", "require", "verify-ca", "verify-full"}, ""},
		// oracledsn only checks require / verify-full; prefer and verify-ca
		// are silently ignored there.
		{"oracle", []string{"", "disable", "require", "verify-full"}, ""},
		// Boolean TLS only; prefer / verify-* collapse to the same switch.
		{"clickhouse", []string{"", "disable", "require"}, ""},
		{"trino", []string{"", "disable", "require"}, ""},
		{"mongo", []string{"", "disable", "require"}, ""},
		// DM's normalizeSSLMode is dead code; sslmode never reaches its DSN.
		{"dm", nil, ""},
		{"dm8", nil, ""},
		{"sqlite", nil, ""},
		{"duckdb", nil, ""},
	}
	for _, tc := range cases {
		got := sslModesFor(tc.engine)
		if strings.Join(got, ",") != strings.Join(tc.want, ",") {
			t.Errorf("sslModesFor(%q) = %v, want %v", tc.engine, got, tc.want)
		}
		if tc.certVis != "" && !certFieldVisible(tc.engine, tc.certVis) {
			t.Errorf("certFieldVisible(%q, %q) = false, want true", tc.engine, tc.certVis)
		}
		if certFieldVisible(tc.engine, "disable") {
			t.Errorf("certFieldVisible(%q, disable) = true, want false", tc.engine)
		}
	}
	// DM refuses a stale SSLMode instead of dropping it silently.
	if sslModeAllowed("dm", "require") {
		t.Fatal("DM accepted SSL mode require, which its driver ignores")
	}
	// Redis consumes require/verify-ca/verify-full in Options but not prefer.
	if sslModeAllowed("redis", "prefer") || !sslModeAllowed("redis", "verify-ca") {
		t.Fatal("Redis SSL mode gating disagrees with dbcore/redis Options")
	}
	// Unknown engines fail closed.
	if sslModeAllowed("unknown-db", "require") {
		t.Fatal("unknown engine accepted SSL require")
	}
}

// TestTunnelFieldHiddenWhereOpenBuiltinIgnoresIt pins that Redis does not
// offer SSH or proxy switches that openBuiltin never executes.
func TestTunnelFieldHiddenWhereOpenBuiltinIgnoresIt(t *testing.T) {
	if connFieldsFor("redis").Tunnel {
		t.Fatal("Redis offers SSH/proxy tunneling, but openBuiltin skips both")
	}
	for _, kind := range []string{"postgres", "mysql", "mssql", "oracle", "clickhouse", "trino", "mongo", "dm"} {
		if !connFieldsFor(kind).Tunnel {
			t.Errorf("%s lost SSH/proxy tunneling", kind)
		}
	}
}

// TestValidateFormAllowsRedisDefaultUserAndRejectsStaleSSL checks the form
// hint for engines whose user is optional and modes the driver ignores.
func TestValidateFormAllowsRedisDefaultUserAndRejectsStaleSSL(t *testing.T) {
	m := newTestModel(t)
	m.editing = connProfile{Kind: "redis", Name: "r", Host: "127.0.0.1", Port: 6379}
	if hint := m.validateForm(); hint != "" {
		t.Fatalf("empty-user Redis form rejected: %q", hint)
	}
	m.editing.SSLMode = "prefer"
	if hint := m.validateForm(); !strings.Contains(hint, "SSL") {
		t.Fatalf("Redis prefer SSL mode not flagged: %q", hint)
	}
	m.editing = connProfile{Kind: "dm", Name: "d", Host: "127.0.0.1", Port: 5236, User: "SYSDBA", SSLMode: "require"}
	if hint := m.validateForm(); !strings.Contains(hint, "SSL") {
		t.Fatalf("DM stale SSL mode not flagged: %q", hint)
	}
}

// TestRedisDatabaseFieldReachesServerSelect opens a real dbcore Redis
// connection built by specFor against a local RESP server and reads back
// the SELECT command the server actually received.
func TestRedisDatabaseFieldReachesServerSelect(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	readCmd := func(r *bufio.Reader) ([]string, error) {
		line, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		if len(line) == 0 || line[0] != '*' {
			return []string{line}, nil
		}
		var n int
		if _, err := fmt.Sscanf(line, "*%d", &n); err != nil {
			return nil, err
		}
		out := make([]string, 0, n)
		for i := 0; i < n; i++ {
			if _, err := r.ReadString('\n'); err != nil {
				return nil, err
			}
			bulk, err := r.ReadString('\n')
			if err != nil {
				return nil, err
			}
			out = append(out, strings.TrimRight(bulk, "\r\n"))
		}
		return out, nil
	}

	cmds := make(chan []string, 64)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				r := bufio.NewReader(c)
				for {
					args, err := readCmd(r)
					if err != nil {
						return
					}
					select {
					case cmds <- args:
					default:
					}
					switch strings.ToUpper(args[0]) {
					case "HELLO":
						// Refuse RESP3 so go-redis falls back to RESP2 and
						// selects the database explicitly via SELECT.
						fmt.Fprint(c, "-ERR unknown command 'HELLO'\r\n")
					case "PING":
						fmt.Fprint(c, "+PONG\r\n")
					case "INFO":
						fmt.Fprint(c, "$1\r\nx\r\n")
					default:
						fmt.Fprint(c, "+OK\r\n")
					}
				}
			}(conn)
		}
	}()

	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	var port int
	fmt.Sscanf(portStr, "%d", &port)
	p := connProfile{Kind: "redis", Name: "redis-db3", Host: host, Port: port, Database: "3"}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := openConnection(ctx, p, "", "", "")
	if err != nil {
		t.Fatalf("openConnection(redis db=3): %v", err)
	}
	defer c.Driver.Close()

	deadline := time.After(5 * time.Second)
	for {
		select {
		case args := <-cmds:
			if len(args) >= 2 && strings.EqualFold(args[0], "SELECT") {
				if args[1] != "3" {
					t.Fatalf("server received SELECT %q, want 3", args[1])
				}
				return
			}
		case <-deadline:
			t.Fatal("server never received SELECT 3: Redis Database field did not take effect")
		}
	}
}
