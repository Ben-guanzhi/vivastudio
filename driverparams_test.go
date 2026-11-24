package main

// driverparams_test.go — the params text round-trips, malformed input is
// reported rather than dropped, and the doc table answers for the options the
// bundled drivers actually read.

import (
	"strings"
	"testing"
)

func TestParamsTextRoundTrip(t *testing.T) {
	pairs, err := parseParamsText("connect_timeout=10,search_path=app,sslmode=require")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(pairs) != 3 || pairs[0].Key != "connect_timeout" || pairs[0].Value != "10" {
		t.Fatalf("pairs = %+v", pairs)
	}
	text, err := serializeParamsText(pairs)
	if err != nil {
		t.Fatalf("serialize: %v", err)
	}
	if text != "connect_timeout=10,search_path=app,sslmode=require" {
		t.Fatalf("round trip = %q", text)
	}
}

func TestParamsValueKeepsEquals(t *testing.T) {
	// Cut splits on the FIRST '=': a value that is itself a URL with query
	// parameters survives.
	pairs, err := parseParamsText("endpoint=http://x/?a=1&b=2")
	if err != nil {
		t.Fatal(err)
	}
	if pairs[0].Value != "http://x/?a=1&b=2" {
		t.Fatalf("value = %q", pairs[0].Value)
	}
}

func TestParamsMalformedIsReported(t *testing.T) {
	for _, text := range []string{"novalue", "=something"} {
		if _, err := parseParamsText(text); err == nil {
			t.Errorf("%q was accepted", text)
		}
	}
	// A value with a comma cannot round-trip the storage format.
	if _, err := serializeParamsText([]paramPair{{Key: "k", Value: "a,b"}}); err == nil {
		t.Fatal("a comma in a value was accepted")
	}
}

func TestSortParamsIsStableByName(t *testing.T) {
	pairs := []paramPair{{Key: "z"}, {Key: "a"}, {Key: "m"}}
	got := sortParams(pairs)
	if got[0].Key != "a" || got[1].Key != "m" || got[2].Key != "z" {
		t.Fatalf("sorted = %+v", got)
	}
}

func TestParamDocOf(t *testing.T) {
	d, known := paramDocOf("CONNECT_TIMEOUT")
	if !known || d.Engines != "PostgreSQL" {
		t.Fatalf("connect_timeout doc = %+v known=%v", d, known)
	}
	d, known = paramDocOf("anything_custom")
	if known {
		t.Fatal("an undocumented key claimed to be known")
	}
	if strings.TrimSpace(d.Note) == "" {
		t.Fatal("an undocumented key has no note")
	}
}

// TestDriverParamsRoundTripViaProfile pins the storage hop: the editor's rows
// serialize into the profile's Params text and parse back to the same pairs.
func TestDriverParamsRoundTripViaProfile(t *testing.T) {
	pairs := []paramPair{
		{Key: "connect_timeout", Value: "30"},
		{Key: "application_name", Value: "vivastudio"},
	}
	text, err := serializeParamsText(pairs)
	if err != nil {
		t.Fatal(err)
	}
	p := connProfile{Name: "x", Kind: "postgresql", Params: text}
	back, err := parseParamsText(p.Params)
	if err != nil {
		t.Fatal(err)
	}
	if len(back) != 2 || back[0].Key != "connect_timeout" || back[1].Key != "application_name" {
		t.Fatalf("round trip = %+v", back)
	}
}
