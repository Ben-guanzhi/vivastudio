package main

// ssh_test.go — the SSH tunnel's unit-level surface: profile round-trip,
// dialog validation and the profile→tunnel-config mapping. A live SSH
// end-to-end needs a real bastion; the tunnel's wire behavior is exercised
// only when VIVASTUDIO_SSH_DSN (user@host:port) and VIVASTUDIO_SSH_TARGET
// (dbhost:dbport) are set, mirroring the live_*_test.go convention.

import (
	"context"
	"testing"
)

func TestSSHProfileRoundTrip(t *testing.T) {
	dir := t.TempDir()
	old := profileDirOverride
	profileDirOverride = dir
	t.Cleanup(func() { profileDirOverride = old })

	name := "ssh-rt"
	p := connProfile{
		Name: name, Kind: "mysql", Host: "10.0.0.5", Port: 3306, User: "app",
		SSHEnabled: true, SSHHost: "bastion", SSHPort: 2222, SSHUser: "ops",
		SSHAuth: "key", SSHKeyPath: `C:\keys\id_ed25519`,
	}
	if warned := saveProfiles([]connProfile{p}, nil, nil, nil); len(warned) != 0 {
		t.Fatalf("save: %v", warned)
	}
	got := loadProfiles()
	if len(got) != 1 {
		t.Fatalf("loaded %d profiles", len(got))
	}
	g := got[0]
	if !g.SSHEnabled || g.SSHHost != "bastion" || g.SSHPort != 2222 ||
		g.SSHUser != "ops" || g.SSHAuth != "key" || g.SSHKeyPath != `C:\keys\id_ed25519` {
		t.Fatalf("ssh fields did not round-trip: %+v", g)
	}
}

func TestSSHConfigOfMapsTheEndpoint(t *testing.T) {
	p := connProfile{
		Host: "db.internal", Port: 5432,
		SSHHost: "bastion", SSHPort: 2222, SSHUser: "ops",
		SSHAuth: "password", SSHKeyPath: "",
	}
	cfg := sshConfigOf(p, "secret")
	if cfg.Host != "bastion" || cfg.Port != 2222 || cfg.User != "ops" || cfg.Motto != "secret" {
		t.Fatalf("bastion side wrong: %+v", cfg)
	}
	// The remote endpoint is the database as seen from the bastion.
	if cfg.RemoteHost != "db.internal" || cfg.RemotePort != 5432 {
		t.Fatalf("remote side wrong: %+v", cfg)
	}
}

func TestSSHTunnelRejectsMissingBastion(t *testing.T) {
	// A config with no host fails fast and clearly — before any dial.
	if _, err := startSSHTunnel(context.Background(), sshTunnelConfig{User: "ops", Auth: "password"}); err == nil {
		t.Fatal("a hostless tunnel config was accepted")
	}
	if _, err := startSSHTunnel(context.Background(), sshTunnelConfig{Host: "h", Auth: "password"}); err == nil {
		t.Fatal("a userless tunnel config was accepted")
	}
}

func TestSSHSaveValidation(t *testing.T) {
	m := newTestModel(t)
	m.editIndex = -1
	m.editing = connProfile{Name: "ssh-v", Kind: "mysql", Host: "db", Port: 3306, User: "app", SSHEnabled: true}
	m.sshPassword = ""
	m.sshPortText = ""
	// No bastion host: refused inline.
	m.saveAndConnect()
	if m.dialogErr == "" {
		t.Fatal("a tunnel without a bastion host was saved")
	}
	// Fill the bastion; the save succeeds and the port defaults to 22.
	m.editing.SSHHost = "bastion"
	m.editing.SSHUser = "ops"
	m.saveAndConnect()
	if m.dialogErr != "" {
		t.Fatalf("a valid ssh form was refused: %s", m.dialogErr)
	}
	saved := loadProfiles()
	if len(saved) != 1 || saved[0].SSHPort != 22 || saved[0].SSHAuth != "password" {
		t.Fatalf("defaults not applied: %+v", saved)
	}
	// A bad ssh port is refused.
	m.editIndex = 0
	m.editing = saved[0]
	m.sshPortText = "99999"
	m.saveAndConnect()
	if m.dialogErr == "" {
		t.Fatal("an out-of-range ssh port was saved")
	}
}
