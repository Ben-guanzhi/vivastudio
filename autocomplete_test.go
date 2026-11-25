package main

// autocomplete_test.go — completion opens as you type, not only on
// Ctrl+Space, and the connection probe uses the ports the user just typed.

import (
	"strings"
	"testing"
)

// TestAutocompleteOpensOnWordCharacter pins the trigger: an edit that leaves
// the caret after at least two word characters opens the list.
func TestAutocompleteOpensOnWordCharacter(t *testing.T) {
	m := newTestModel(t)
	m.schemas = []schemaNode{{Name: "public", Tables: []tableNode{
		{Schema: "public", Name: "users", Columns: nil},
	}}}
	m.query.SetText("SELECT * FROM us")
	m.autocompleteAfterTyping()
	if !m.completeOpen {
		t.Fatal("typing a word did not open the completion")
	}
	found := false
	for _, c := range m.completeOpts {
		if c == "users" {
			found = true
		}
	}
	if !found {
		t.Fatalf("the table is missing from %v", m.completeOpts)
	}
}

func TestAutocompleteStaysQuiet(t *testing.T) {
	cases := map[string]string{
		"a space":         "SELECT ",         // between tokens
		"a newline":       "SELECT\n",        // ditto
		"a single letter": "SELECT * FROM u", // too short a prefix
		"a quote":         "SELECT 'x",       // inside a string, not a word
		"an operator":     "SELECT 1+",       // not an identifier
	}
	for name, text := range cases {
		m := newTestModel(t)
		m.query.SetText(text)
		m.autocompleteAfterTyping()
		if m.completeOpen {
			t.Errorf("%s opened the completion (text %q)", name, text)
		}
	}
}

func TestAutocompleteDoesNotFightAnOpenPopup(t *testing.T) {
	m := newTestModel(t)
	m.schemas = []schemaNode{{Name: "public", Tables: []tableNode{{Schema: "public", Name: "users"}}}}
	m.query.SetText("SELECT * FROM us")
	m.openComplete()
	before := len(m.completeOpts)
	// Typing more while the popup is open must not reopen or duplicate it.
	m.query.SetText("SELECT * FROM use")
	m.autocompleteAfterTyping()
	if len(m.completeOpts) != before {
		t.Fatalf("the open popup was rebuilt: %d -> %d candidates", before, len(m.completeOpts))
	}
}

// TestTestConnectionUsesTypedPorts is the probe defect: the dialog edits the
// port as TEXT, and the probe used the profile's port BEFORE the edit — so a
// perfectly typed form could fail to connect.
func TestTestConnectionUsesTypedPorts(t *testing.T) {
	m := newTestModel(t)
	m.editing = connProfile{Name: "p", Kind: "mysql", Host: "db.example.com", Port: 3306}
	m.portText = "3307"
	m.testConnection()
	if got := m.testConnKey.profile.Port; got != 3307 {
		t.Fatalf("the probe used port %d, want the typed 3307", got)
	}
}

func TestTestConnectionDefaultsThePort(t *testing.T) {
	m := newTestModel(t)
	m.editing = connProfile{Name: "p", Kind: "mysql", Host: "db.example.com", Port: 0}
	m.portText = ""
	m.testConnection()
	if got := m.testConnKey.profile.Port; got == 0 {
		t.Fatal("the probe ran with no port at all")
	}
}

func TestTestConnectionIgnoresGarbagePort(t *testing.T) {
	m := newTestModel(t)
	m.editing = connProfile{Name: "p", Kind: "mysql", Host: "h", Port: 3306}
	// Save reports the parse error; the probe must not send port 0.
	m.portText = "not-a-port"
	m.testConnection()
	if got := m.testConnKey.profile.Port; got != 3306 {
		t.Fatalf("a garbage port became %d", got)
	}
}

// TestApplyPortFieldsCoversAllThreePorts keeps the SSH and proxy ports on the
// same footing — the same bug would have hit them.
func TestApplyPortFieldsCoversAllThreePorts(t *testing.T) {
	m := newTestModel(t)
	m.portText = "3307"
	m.sshPortText = "2222"
	m.proxyPortText = "1081"
	p := connProfile{Kind: "mysql", SSHEnabled: true, ProxyEnabled: true}
	m.applyPortFields(&p)
	if p.Port != 3307 || p.SSHPort != 2222 || p.ProxyPort != 1081 {
		t.Fatalf("ports = %d/%d/%d", p.Port, p.SSHPort, p.ProxyPort)
	}
}

// TestAutocompletePrefixIsVisibleInThePopup keeps the UX honest: the popup
// replaces the word being typed, so its header must show that word.
func TestAutocompletePrefixIsVisibleInThePopup(t *testing.T) {
	m := newTestModel(t)
	m.schemas = []schemaNode{{Name: "public", Tables: []tableNode{{Schema: "public", Name: "orders"}}}}
	m.query.SetText("SELECT * FROM ord")
	m.autocompleteAfterTyping()
	if !strings.EqualFold(m.completeWord, "ord") {
		t.Fatalf("the popup's prefix = %q", m.completeWord)
	}
}

func TestTestConnectionClearsDisabledProxy(t *testing.T) {
	m := newTestModel(t)
	// The saved profile still carries a proxy TYPE from an earlier config,
	// but the checkbox is off in this dialog.
	m.editing = connProfile{
		Name: "p", Kind: "mysql", Host: "h", Port: 3306,
		ProxyEnabled: false, ProxyType: "socks5", ProxyHost: "", ProxyPort: 0,
	}
	m.testConnection()
	got := m.testConnKey.profile
	if got.ProxyType != "" || got.ProxyPort != 0 {
		t.Fatalf("a disabled proxy still reached the probe: type=%q port=%d", got.ProxyType, got.ProxyPort)
	}
}

func TestTestConnectionKeepsEnabledProxy(t *testing.T) {
	m := newTestModel(t)
	m.editing = connProfile{
		Name: "p", Kind: "mysql", Host: "h", Port: 3306,
		ProxyEnabled: true, ProxyType: "socks5", ProxyHost: "proxy.local", ProxyPort: 1080,
	}
	m.proxyPortText = "1081"
	m.testConnection()
	got := m.testConnKey.profile
	if got.ProxyType != "socks5" || got.ProxyHost != "proxy.local" || got.ProxyPort != 1081 {
		t.Fatalf("enabled proxy lost: %+v", got)
	}
}
