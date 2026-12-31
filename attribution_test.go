package main

import "testing"

// TestServerAttributionDefaults pins the per-engine default client identity
// sent to the server when the user has not configured the option themselves,
// and that an explicit user value (in any key casing) is never overwritten.
func TestServerAttributionDefaults(t *testing.T) {
	defaults := []struct {
		kind, key, want string
	}{
		{"postgresql", "application_name", "vivastudio"},
		{"mysql", "connectionAttributes", "program_name:vivastudio"},
		{"mariadb", "connectionAttributes", "program_name:vivastudio"},
		{"mssql", "app name", "vivastudio"},
		{"oracle", "PROGRAM", "vivastudio"},
	}
	for _, c := range defaults {
		got := plugindriverConnectParams(connProfile{Name: "p", Kind: c.kind}, "").Options
		if got[c.key] != c.want {
			t.Errorf("%s: %s = %q, want %q", c.kind, c.key, got[c.key], c.want)
		}
	}
	if got := plugindriverConnectParams(connProfile{Name: "p", Kind: "sqlite", File: ":memory:"}, "").Options; got["application_name"] != "" {
		t.Errorf("sqlite got an attribution option: %v", got)
	}
	overrides := []struct {
		kind, params, key string
	}{
		{"postgresql", "application_name=mine", "application_name"},
		{"mysql", "connectionAttributes=program_name:mine", "connectionAttributes"},
		{"mssql", "Application Name=mine", "app name"},
		{"oracle", "program=mine", "PROGRAM"},
	}
	for _, c := range overrides {
		got := plugindriverConnectParams(connProfile{Name: "p", Kind: c.kind, Params: c.params}, "").Options
		if got[c.key] == "vivastudio" || got[c.key] == "program_name:vivastudio" {
			t.Errorf("%s: explicit %s was overwritten: %v", c.kind, c.params, got)
		}
	}
}
