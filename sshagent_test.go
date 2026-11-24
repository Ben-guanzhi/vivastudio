package main

// sshagent_test.go — SSH agent authentication, proved against a real agent
// server. The agent protocol is the part that matters: the client must list
// the identities the agent holds and be able to sign through it. A mock
// would not prove the socket is spoken correctly.

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// agentServer starts an in-process SSH agent holding one generated key and
// returns its tcp:// address plus the key's signer.
func agentServer(t *testing.T, withKey bool) (string, ssh.Signer) {
	t.Helper()
	keyring := agent.NewKeyring()
	var signer ssh.Signer
	if withKey {
		_, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatalf("generate key: %v", err)
		}
		if err := keyring.Add(agent.AddedKey{PrivateKey: priv}); err != nil {
			t.Fatalf("add key: %v", err)
		}
		signer, err = ssh.NewSignerFromKey(priv)
		if err != nil {
			t.Fatalf("signer: %v", err)
		}
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("agent listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_ = agent.ServeAgent(keyring, c)
			}(conn)
		}
	}()
	return "tcp://" + ln.Addr().String(), signer
}

// TestSSHAgentSignersListsAndSigns proves the whole path: connect to the
// agent, list its identity, and use it to sign something that verifies
// against the corresponding public key.
func TestSSHAgentSignersListsAndSigns(t *testing.T) {
	addr, want := agentServer(t, true)
	signers, closer, err := sshAgentSigners(addr)
	if err != nil {
		t.Fatalf("sshAgentSigners: %v", err)
	}
	defer closer.Close()
	if len(signers) != 1 {
		t.Fatalf("signers = %d, want 1", len(signers))
	}
	if !bytes.Equal(signers[0].PublicKey().Marshal(), want.PublicKey().Marshal()) {
		t.Fatal("the agent's identity is not the key that was loaded")
	}
	// Signing goes back through the agent, so a passing verify proves the
	// socket is still usable after the listing.
	data := []byte("prove the agent signs")
	sig, err := signers[0].Sign(rand.Reader, data)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if err := want.PublicKey().Verify(data, sig); err != nil {
		t.Fatalf("the agent's signature does not verify: %v", err)
	}
}

// TestSSHAgentEmptyIsAClearError pins the message a user sees when the agent
// holds nothing: "run ssh-add", not a bare protocol error.
func TestSSHAgentEmptyIsAClearError(t *testing.T) {
	addr, _ := agentServer(t, false)
	if _, _, err := sshAgentSigners(addr); err == nil {
		t.Fatal("an empty agent was accepted")
	} else if !bytes.Contains([]byte(err.Error()), []byte("ssh-add")) {
		t.Fatalf("the error does not tell the user what to do: %v", err)
	}
}

// TestSSHAgentChoicesAndLabels covers the dialog's auth selector.
func TestSSHAgentChoicesAndLabels(t *testing.T) {
	choices := sshAuthChoices()
	var hasAgent bool
	for _, c := range choices {
		if c == "agent" {
			hasAgent = true
		}
	}
	if !hasAgent {
		t.Fatalf("the auth choices do not offer the agent: %v", choices)
	}
	if got := sshAuthLabel("agent"); got == "" {
		t.Fatal("the agent has no label")
	}
}

// TestSSHAgentMethodIsBuildable checks the switch dispatch: an agent config
// yields an auth method (and a closer) rather than falling through to the
// password branch.
func TestSSHAgentMethodIsBuildable(t *testing.T) {
	addr, _ := agentServer(t, true)
	auth, closer, err := sshAuthMethod(sshTunnelConfig{Auth: "agent", AgentSocket: addr})
	if err != nil {
		t.Fatalf("sshAuthMethod: %v", err)
	}
	if auth == nil {
		t.Fatal("no auth method")
	}
	if closer == nil {
		t.Fatal("the agent connection has no closer")
	}
	_ = closer.Close()
	// A password config still yields the password method, no closer.
	pwAuth, pwCloser, err := sshAuthMethod(sshTunnelConfig{Auth: "password", Motto: "x"})
	if err != nil || pwAuth == nil || pwCloser != nil {
		t.Fatalf("password auth = %v, closer = %v, err = %v", pwAuth, pwCloser, err)
	}
}
