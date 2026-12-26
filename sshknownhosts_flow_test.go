package main

// sshknownhosts_flow_test.go — stage D, the parts of the trust flow that
// sshknownhosts_test.go drives by hand.
//
// Status: active. Stage: docs/evolution-plan-2.md D (2026-12-26).
//
// The connect effect handing a real tunnel's host-key stop to the dialog and
// taking the retried connect back; the connect a retry is re-armed with; a pin
// file nobody can parse; and what a refused key change says. The bastion is
// the in-process server from sshknownhosts_test.go, on a loopback port.

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// unknownHostKey is the stop a dial at address returns for key.
func unknownHostKey(address string, key ssh.PublicKey) *sshHostKeyPromptError {
	return &sshHostKeyPromptError{
		Address:     address,
		Fingerprint: ssh.FingerprintSHA256(key),
		KeyType:     key.Type(),
		Key:         key,
	}
}

// withBogusPlugin declares a plugin for kind whose binary does not exist, so
// a connect gets as far as the tunnel before it fails — past the host key
// step, which is the part under test.
func withBogusPlugin(t *testing.T, kind string) {
	t.Helper()
	plugins.mu.Lock()
	old, had := plugins.specs[kind]
	plugins.specs[kind] = pluginSpec{Path: filepath.Join(t.TempDir(), "no-such-plugin.exe"), Kind: kind}
	plugins.mu.Unlock()
	t.Cleanup(func() {
		plugins.mu.Lock()
		defer plugins.mu.Unlock()
		if had {
			plugins.specs[kind] = old
		} else {
			delete(plugins.specs, kind)
		}
	})
}

// TestSSHTrustFlowsThroughTheConnectEffect is the path a person actually
// takes: the connect effect dials a bastion and stops at its unrecognized key
// before any password is sent; the dialog asks; 信任并继续 pins the key and
// re-arms the connect; the second dial gets past the key and on to
// authentication. Handing handleSSHHostKeyError a made-up error, as the
// dialog test does, cannot show that the real one survives the effect.
func TestSSHTrustFlowsThroughTheConnectEffect(t *testing.T) {
	m := newTestModel(t)
	withBogusPlugin(t, "mysql")
	hostPub, hostSigner := sshTestKey(t)
	_, port, authAttempts := startSSHTestServer(t, hostSigner, "pw")
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))

	m.gen++
	m.connectKey = connectKey{profile: connProfile{
		Name: "tunnel-e2e", Kind: "mysql", Host: "db", Port: 3306, User: "app",
		SSHEnabled: true, SSHHost: "127.0.0.1", SSHPort: port, SSHUser: "ops", SSHAuth: "password",
	}, password: "db", sshPassword: "pw", gen: m.gen}
	m.requestRepaint()

	driver := open(t, m)
	settle(t, driver, func() bool { return m.sshPendingHostKey != nil })
	if got := atomic.LoadInt32(authAttempts); got != 0 {
		t.Fatalf("the first connect sent %d password attempt(s) before the key was trusted", got)
	}
	if m.connectErr != "" {
		t.Fatalf("the unknown key was reported as a connect failure instead of a question:\n%s", m.connectErr)
	}
	for _, want := range []string{"确认 SSH 主机密钥", address, ssh.FingerprintSHA256(hostPub)} {
		if !shows(driver, want) {
			t.Fatalf("the trust dialog does not show %q", want)
		}
	}

	clickName(t, driver, "信任并继续")
	// The re-armed connect passes the key and authenticates, then fails as an
	// ordinary connect failure (the test bastion forwards nothing).
	settle(t, driver, func() bool { return m.sshPendingHostKey == nil && m.connectErr != "" })
	if got := atomic.LoadInt32(authAttempts); got != 1 {
		t.Fatalf("password attempts = %d, want 1: the trusted key did not get as far as authenticating", got)
	}
	if strings.Contains(m.connectErr, ssh.FingerprintSHA256(hostPub)) {
		t.Fatalf("the second connect stopped at the host key again:\n%s", m.connectErr)
	}
	data, err := os.ReadFile(filepath.Join(profileDirOverride, sshKnownHostsFile))
	if err != nil {
		t.Fatalf("no pin file after trust: %v", err)
	}
	if want := knownhosts.Line([]string{address}, hostPub); !strings.Contains(string(data), want) {
		t.Fatalf("pin file = %q, want the bastion's line %q", data, want)
	}
}

// TestSSHTrustReconnectsWithTheConnectThatStopped: 信任并继续 re-arms the
// connect that stopped, with the profile and secrets it already carried — not
// whatever the model holds by the time the button is pressed.
func TestSSHTrustReconnectsWithTheConnectThatStopped(t *testing.T) {
	m := newTestModel(t)
	pub, _ := sshTestKey(t)
	m.connectKey = connectKey{profile: connProfile{Name: "prod", Kind: "mysql", Host: "db", Port: 3306},
		password: "db-secret", sshPassword: "ssh-secret", proxyPassword: "proxy-secret", gen: 1}
	if !m.handleSSHHostKeyError(unknownHostKey("bastion.example.com:2222", pub), m.connectKey, false) {
		t.Fatal("an unknown host key was not offered for trust")
	}
	// The dialog is up; meanwhile the model's key moves on, as it would if
	// another connect were armed behind the modal.
	m.connectKey = connectKey{profile: connProfile{Name: "someone-else", Kind: "mysql"}, gen: 99}
	genBefore := m.gen

	m.sshAcceptPendingHostKey()

	if m.sshPendingHostKey != nil {
		t.Fatal("the key is still pending after trust")
	}
	k := m.connectKey
	if k.gen != genBefore+1 || k.profile.Name != "prod" {
		t.Fatalf("the connect that stopped was not re-armed: gen %d -> %d, profile %q", genBefore, k.gen, k.profile.Name)
	}
	if k.password != "db-secret" || k.sshPassword != "ssh-secret" || k.proxyPassword != "proxy-secret" {
		t.Fatal("the reconnect lost the secrets its key already carried")
	}
}

// TestSSHProbeTrustRerunsTheProbeAndLeavesTheConnectAlone: a probe that
// stopped on an unknown key is re-run after trust, and the saved-profile
// connect is not.
func TestSSHProbeTrustRerunsTheProbeAndLeavesTheConnectAlone(t *testing.T) {
	m := newTestModel(t)
	pub, _ := sshTestKey(t)
	m.testConnKey = connectKey{profile: connProfile{Name: "probe", Kind: "mysql"}, password: "db", sshPassword: "pw", gen: 5}
	m.connectKey = connectKey{profile: connProfile{Name: "prod", Kind: "mysql"}, gen: 3}
	if !m.handleSSHHostKeyError(unknownHostKey("bastion.example.com:2222", pub), m.testConnKey, true) {
		t.Fatal("an unknown host key was not offered for trust")
	}

	m.sshAcceptPendingHostKey()

	if m.sshPendingHostKey != nil {
		t.Fatal("the key is still pending after trust")
	}
	if !m.testing || m.testGen != m.gen || m.testConnKey.gen != m.gen || m.testConnKey.profile.Name != "probe" {
		t.Fatalf("the probe was not re-run: testing=%v testGen=%d key=%+v", m.testing, m.testGen, m.testConnKey)
	}
	if m.testConnKey.password != "db" || m.testConnKey.sshPassword != "pw" {
		t.Fatal("the re-run probe lost its secrets")
	}
	if m.connectKey.gen != 3 {
		t.Fatalf("the saved-profile connect was re-armed by a probe's trust: gen %d", m.connectKey.gen)
	}
}

// startConnectionCounter listens on a loopback port and counts every
// connection that reaches it, closing each at once. A tunnel that fails only
// after dialing still shows up here.
func startConnectionCounter(t *testing.T) (port int, conns *atomic.Int32) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	conns = new(atomic.Int32)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			conns.Add(1)
			_ = c.Close()
		}
	}()
	_, portStr, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, err = strconv.Atoi(portStr)
	if err != nil {
		t.Fatal(err)
	}
	return port, conns
}

// TestSSHTunnelDoesNotDialWithAnUnreadablePinFile: a pin file nobody can
// parse stops the tunnel before it starts. Nothing reaches the bastion's
// address — not a version string, not a handshake — and the failure is classed
// with the host key, not with the tunnel settings.
func TestSSHTunnelDoesNotDialWithAnUnreadablePinFile(t *testing.T) {
	dir := sshTestProfileDir(t)
	path := filepath.Join(dir, sshKnownHostsFile)
	port, conns := startConnectionCounter(t)
	if err := os.WriteFile(path, []byte("this is not a known_hosts line\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	tunnel, err := startSSHTunnel(context.Background(), sshTunnelConfig{
		Host: "127.0.0.1", Port: port, User: "ops", Auth: "password", Motto: "pw",
		RemoteHost: "127.0.0.1", RemotePort: 5432,
	})
	if err == nil {
		tunnel.Close()
		t.Fatal("the tunnel came up with a pin file nobody can parse")
	}
	if !errors.Is(err, errSSHHostKeyUnreadable) {
		t.Fatalf("err = %v, want errSSHHostKeyUnreadable", err)
	}
	if !strings.Contains(err.Error(), path) {
		t.Fatalf("the error does not name the pin file: %v", err)
	}
	// The listener closes each connection before the client can see it fail,
	// so a dial that happened is counted by the time the tunnel reports.
	if got := conns.Load(); got != 0 {
		t.Fatalf("the dial reached the bastion's address %d time(s) despite a pin file nobody can parse", got)
	}
	d := diagnoseConnectError(err, "mysql")
	if d.Category != "ssh-hostkey" {
		t.Fatalf("category = %q, want ssh-hostkey (the text patterns would have said tunnel): %+v", d.Category, d)
	}
}

// TestSSHRecordKnownHostAppendsAfterALineWithoutNewline: a hand-edited pin
// file may lack its final newline. The next pin must land on a line of its
// own, and both keys must still verify.
func TestSSHRecordKnownHostAppendsAfterALineWithoutNewline(t *testing.T) {
	dir := sshTestProfileDir(t)
	path := filepath.Join(dir, sshKnownHostsFile)
	seeded, _ := sshTestKey(t)
	added, _ := sshTestKey(t)
	if err := os.WriteFile(path, []byte(knownhosts.Line([]string{"seeded.example.com:2222"}, seeded)), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := recordSSHKnownHost("second.example.com:2222", added); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(data), "\n"); got != 2 {
		t.Fatalf("the pin file has %d line breaks, want 2:\n%s", got, data)
	}
	cb, err := knownhosts.New(path)
	if err != nil {
		t.Fatalf("the pin file no longer parses: %v\n%s", err, data)
	}
	remote := &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 2222}
	for addr, key := range map[string]ssh.PublicKey{"seeded.example.com:2222": seeded, "second.example.com:2222": added} {
		if err := cb(addr, remote, key); err != nil {
			t.Fatalf("%s: %v — a pinned key stopped verifying", addr, err)
		}
	}
}

// TestSSHChangedKeyRefusalNamesBothKeys: a refusal a person cannot check is a
// refusal they will work around. The error names the fingerprint on file and
// the one the server offered; the hint says where the file is.
func TestSSHChangedKeyRefusalNamesBothKeys(t *testing.T) {
	dir := sshTestProfileDir(t)
	pinned, _ := sshTestKey(t)
	offered, _ := sshTestKey(t)
	cb, err := sshHostKeyCallback(nil)
	if err != nil {
		t.Fatal(err)
	}
	const addr = "bastion.example.com:2222"
	remote := &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 2222}
	if err := recordSSHKnownHost(addr, pinned); err != nil {
		t.Fatal(err)
	}

	err = cb(addr, remote, offered)
	if !errors.Is(err, errSSHHostKeyMismatch) {
		t.Fatalf("changed key error = %v, want errSSHHostKeyMismatch", err)
	}
	for _, want := range []string{ssh.FingerprintSHA256(pinned), ssh.FingerprintSHA256(offered)} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("the refusal does not name %s:\n%s", want, err)
		}
	}
	d := diagnoseConnectError(err, "mysql")
	if d.Category != "ssh-hostkey" {
		t.Fatalf("category = %q, want ssh-hostkey: %+v", d.Category, d)
	}
	if !strings.Contains(d.Hint, filepath.Join(dir, sshKnownHostsFile)) {
		t.Fatalf("the hint does not say where the pin file is: %q", d.Hint)
	}
}
