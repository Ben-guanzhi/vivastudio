package main

// sshknownhosts_test.go — stage D (docs/evolution-plan-2.md) host-key tests.
// Everything runs offline against 127.0.0.1 listeners and a TempDir profile
// directory; the real-handshake test counts authentication attempts on the
// server to prove refusal happens BEFORE password/publickey auth.

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	gfx "github.com/vivaui/viva/gfx"
	"sync/atomic"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func sshTestKey(t *testing.T) (ssh.PublicKey, ssh.Signer) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return signer.PublicKey(), signer
}

func sshTestProfileDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	old := profileDirOverride
	profileDirOverride = dir
	t.Cleanup(func() { profileDirOverride = old })
	return dir
}

// startSSHTestServer runs a local SSH server presenting hostKey and accepting
// the given password; authAttempts counts every password/publickey attempt.
func startSSHTestServer(t *testing.T, hostKey ssh.Signer, password string) (addr string, port int, authAttempts *int32) {
	t.Helper()
	authAttempts = new(int32)
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			atomic.AddInt32(authAttempts, 1)
			if string(pass) == password {
				return nil, nil
			}
			return nil, fmt.Errorf("wrong password")
		},
		PublicKeyCallback: func(c ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			atomic.AddInt32(authAttempts, 1)
			return nil, nil
		},
	}
	cfg.AddHostKey(hostKey)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	_, pStr, _ := net.SplitHostPort(ln.Addr().String())
	var portN int
	_, _ = fmt.Sscanf(pStr, "%d", &portN)
	go func() {
		for {
			raw, err := ln.Accept()
			if err != nil {
				return
			}
			go func(nc net.Conn) {
				defer nc.Close()
				srv, chans, reqs, err := ssh.NewServerConn(nc, cfg)
				if err != nil {
					return
				}
				defer srv.Close()
				go ssh.DiscardRequests(reqs)
				for ch := range chans {
					if ch.ChannelType() != "direct-tcpip" {
						_ = ch.Reject(ssh.UnknownChannelType, "unsupported")
						continue
					}
					_ = ch.Reject(ssh.Prohibited, "no forwarding needed in test")
				}
			}(raw)
		}
	}()
	return ln.Addr().String(), portN, authAttempts
}

func TestSSHHostKeyCallbackPinAndChange(t *testing.T) {
	sshTestProfileDir(t)
	key1, _ := sshTestKey(t)
	key2, _ := sshTestKey(t)
	cb, err := sshHostKeyCallback(nil)
	if err != nil {
		t.Fatal(err)
	}
	addr := "bastion.example:2222"
	remote := &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 2222}

	// 1. Unknown host: returns typed prompt error and writes NOTHING.
	err = cb(addr, remote, key1)
	var prompt *sshHostKeyPromptError
	if !errors.As(err, &prompt) {
		t.Fatalf("unknown host error = %v, want *sshHostKeyPromptError", err)
	}
	if prompt.Fingerprint != ssh.FingerprintSHA256(key1) || !strings.HasPrefix(prompt.Fingerprint, "SHA256:") {
		t.Fatalf("fingerprint = %q", prompt.Fingerprint)
	}
	path, _ := sshKnownHostsPath()
	data, rerr := os.ReadFile(path)
	if rerr != nil || len(data) != 0 {
		t.Fatalf("unknown host touched known_hosts: data=%q err=%v", data, rerr)
	}

	// 2. Record key, read back: callback passes silently.
	if err := recordSSHKnownHost(addr, key1); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(path)
	if !strings.Contains(string(data), "[bastion.example]:2222 ssh-ed25519 ") {
		t.Fatalf("known_hosts line missing non-22 bracket form: %q", data)
	}
	if err := cb(addr, remote, key1); err != nil {
		t.Fatalf("pinned host did not pass silently: %v", err)
	}

	// 3. Same host, different key: hard mismatch, NEVER a prompt error.
	err = cb(addr, remote, key2)
	if !errors.Is(err, errSSHHostKeyMismatch) {
		t.Fatalf("changed key error = %v, want errSSHHostKeyMismatch", err)
	}
	var p2 *sshHostKeyPromptError
	if errors.As(err, &p2) {
		t.Fatal("changed key must not be offered as an unknown-host prompt")
	}

	// 4. Pre-seeded bare host (port 22 OpenSSH format) and @revoked.
	seedPath := filepath.Join(filepath.Dir(path), sshKnownHostsFile)
	revokedKey, _ := sshTestKey(t)
	f, err := os.OpenFile(seedPath, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, werr := f.WriteString(knownhosts.Line([]string{"port22.example:22"}, key1) + "\n" +
		"@revoked " + knownhosts.Line([]string{"revoked.example:22"}, revokedKey) + "\n")
	_ = f.Close()
	if werr != nil {
		t.Fatal(werr)
	}
	if err := cb("port22.example:22", &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 22}, key1); err != nil {
		t.Fatalf("pre-seeded bare-host entry rejected: %v", err)
	}
	if err := cb("revoked.example:22", &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 22}, revokedKey); !errors.Is(err, errSSHHostKeyRevoked) {
		t.Fatalf("@revoked entry error = %v, want errSSHHostKeyRevoked", err)
	}
}

// TestSSHHostKeyRefusesBeforeAuth is the wire-level proof: startSSHTunnel
// refuses an unpinned host BEFORE sending any password (server sees 0 auth
// attempts), then accepts and authenticates once the fingerprint is pinned.
func TestSSHHostKeyRefusesBeforeAuth(t *testing.T) {
	sshTestProfileDir(t)
	hostPub, hostSigner := sshTestKey(t)
	addr, port, authAttempts := startSSHTestServer(t, hostSigner, "s3cret-pw")

	cfg := sshTunnelConfig{
		Host: "127.0.0.1", Port: port, User: "ops", Auth: "password", Motto: "s3cret-pw",
		RemoteHost: "127.0.0.1", RemotePort: 5432,
	}
	_, err := startSSHTunnel(context.Background(), cfg)
	var prompt *sshHostKeyPromptError
	if !errors.As(err, &prompt) {
		t.Fatalf("unpinned tunnel error = %v, want *sshHostKeyPromptError", err)
	}
	if got := atomic.LoadInt32(authAttempts); got != 0 {
		t.Fatalf("server saw %d auth attempts before host-key trust; want 0", got)
	}
	// Fingerprint shown to the user must match the server's actual key.
	if prompt.Fingerprint != ssh.FingerprintSHA256(hostPub) {
		t.Fatalf("prompt fingerprint %q != server %q", prompt.Fingerprint, ssh.FingerprintSHA256(hostPub))
	}
	if prompt.Key == nil || ssh.FingerprintSHA256(prompt.Key) != prompt.Fingerprint {
		t.Fatal("prompt error did not carry the public key")
	}

	// Pin the key (what the user clicking Trust does) and reconnect.
	if err := recordSSHKnownHost(prompt.Address, prompt.Key); err != nil {
		t.Fatal(err)
	}
	tun, err := startSSHTunnel(context.Background(), cfg)
	if err != nil {
		t.Fatalf("pinned tunnel failed: %v", err)
	}
	tun.Close()
	if got := atomic.LoadInt32(authAttempts); got < 1 {
		t.Fatalf("pinned tunnel authenticated %d times, want >= 1", got)
	}

	// Now corrupt the pin (key rotated on server): must fail BEFORE auth too.
	wrongPub, _ := sshTestKey(t)
	path, _ := sshKnownHostsPath()
	_ = os.WriteFile(path, []byte(knownhosts.Line([]string{net.JoinHostPort("127.0.0.1", fmt.Sprint(port))}, wrongPub)+"\n"), 0o600)
	before := atomic.LoadInt32(authAttempts)
	_, err = startSSHTunnel(context.Background(), cfg)
	if !errors.Is(err, errSSHHostKeyMismatch) {
		t.Fatalf("changed-key tunnel error = %v, want errSSHHostKeyMismatch", err)
	}
	if got := atomic.LoadInt32(authAttempts); got != before {
		t.Fatalf("changed-key refusal still attempted auth: before=%d after=%d", before, got)
	}
	_ = addr
}

func TestSSHHostKeyDialogAcceptAndReject(t *testing.T) {
	pub, _ := sshTestKey(t)
	newPendingModel := func(t *testing.T, isTest bool) *model {
		m := newTestModel(t)
		m.editing = connProfile{Name: "probe", Kind: "nonexistent-kind", Host: "127.0.0.1"}
		key := connectKey{profile: m.editing, sshPassword: "pw", gen: 0}
		ok := m.handleSSHHostKeyError(&sshHostKeyPromptError{
			Address: "bastion.example:2222", Fingerprint: ssh.FingerprintSHA256(pub),
			KeyType: pub.Type(), Key: pub,
		}, key, isTest)
		if !ok || m.sshPendingHostKey == nil {
			t.Fatal("handleSSHHostKeyError did not open the prompt")
		}
		return m
	}
	// Reject via Cancel button: closes, writes nothing, does not re-arm.
	m1 := newPendingModel(t, true)
	path, _ := sshKnownHostsPath()
	d1 := open(t, m1)
	settle(t, d1, func() bool { return shows(d1, "确认 SSH 主机密钥") && shows(d1, ssh.FingerprintSHA256(pub)) })
	clickName(t, d1, "取消")
	settle(t, d1, func() bool { return m1.sshPendingHostKey == nil })
	if data, _ := os.ReadFile(path); strings.Contains(string(data), ssh.FingerprintSHA256(pub)) || strings.Contains(string(data), "bastion.example") {
		t.Fatalf("cancel wrote known_hosts: %q", data)
	}
	if m1.testGen != 0 {
		t.Fatalf("cancel re-armed test: testGen=%d", m1.testGen)
	}

	// Reject via Escape (Dismissed path): closes, writes nothing.
	m2 := newPendingModel(t, false)
	path2, _ := sshKnownHostsPath()
	d2 := open(t, m2)
	settle(t, d2, func() bool { return shows(d2, "确认 SSH 主机密钥") })
	if err := d2.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	settle(t, d2, func() bool { return m2.sshPendingHostKey == nil })
	if data, _ := os.ReadFile(path2); strings.Contains(string(data), "bastion.example") {
		t.Fatalf("escape dismissal wrote known_hosts: %q", data)
	}

	// Accept for a testConnection prompt: writes key AND re-arms testConnKey.
	m3 := newPendingModel(t, true)
	path3, _ := sshKnownHostsPath()
	d3 := open(t, m3)
	settle(t, d3, func() bool { return shows(d3, "信任并继续") })
	clickName(t, d3, "信任并继续")
	settle(t, d3, func() bool { return m3.sshPendingHostKey == nil })
	if m3.testGen == 0 || m3.testConnKey.gen != m3.testGen {
		t.Fatalf("trust did not re-arm testConnKey: testGen=%d key.gen=%d", m3.testGen, m3.testConnKey.gen)
	}
	if err := sshTestVerifyPinned(t, path3, "bastion.example:2222", pub); err != nil {
		t.Fatalf("pinned key did not verify: %v", err)
	}

	// Accept for a main connect prompt: re-arms m.connectKey.
	m4 := newPendingModel(t, false)
	d4 := open(t, m4)
	settle(t, d4, func() bool { return shows(d4, "信任并继续") })
	clickName(t, d4, "信任并继续")
	settle(t, d4, func() bool { return m4.sshPendingHostKey == nil })
	if m4.connectKey.gen == 0 || m4.connectKey.gen != m4.gen {
		t.Fatalf("trust did not re-arm connectKey: gen=%d key.gen=%d", m4.gen, m4.connectKey.gen)
	}

	// A key-mismatch error is never routed to the prompt dialog.
	mm := newTestModel(t)
	if mm.handleSSHHostKeyError(fmt.Errorf("%w: x", errSSHHostKeyMismatch), connectKey{}, false) || mm.sshPendingHostKey != nil {
		t.Fatal("mismatch error must not open the trust prompt")
	}
}

func sshTestVerifyPinned(t *testing.T, path, addr string, key ssh.PublicKey) error {
	t.Helper()
	cb, err := knownhosts.New(path)
	if err != nil {
		return err
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	n, err := strconv.Atoi(port)
	if err != nil {
		return err
	}
	return cb(addr, &net.TCPAddr{IP: net.ParseIP(host), Port: n}, key)
}
