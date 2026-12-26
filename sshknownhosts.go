package main

// sshknownhosts.go — SSH bastion host-key verification (known_hosts pin +
// prompt-on-first-use). Replaces the old ssh.InsecureIgnoreHostKey callback.
//
// Status: active. Stage: added 2026-12-26 (docs/evolution-plan-2.md stage D).
//
// Trust model (DBeaver's prompt-accept flow, with strict change refusal):
//   - File: <profileDir>/known_hosts in OpenSSH format. A user may pre-seed it
//     and pre-seeded hosts pass silently.
//   - Unknown host: the host key callback runs during the SSH key exchange,
//     BEFORE any user authentication (x/crypto/ssh client.go calls
//     HostKeyCallback from the handshake, then clientAuthenticate). It returns
//     a typed *sshHostKeyPromptError instead of connecting; the UI shows the
//     SHA256 fingerprint and asks.
//   - Accept: the key is appended to known_hosts, read back through
//     knownhosts to prove it landed, and the pending connect/test retried.
//   - Reject: nothing is written and nothing is re-armed, so no password, key
//     or agent signature is ever sent to that host.
//   - Key mismatch / @revoked: hard failure — never offered for acceptance.
//   - Unreadable pin file: the tunnel is not started, so nothing is dialed
//     against a host no pin can vouch for.

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/ui"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// sshKnownHostsFile is the known_hosts filename inside the profile directory.
const sshKnownHostsFile = "known_hosts"

var (
	errSSHHostKeyMismatch   = errors.New("SSH host key mismatch (known_hosts)")
	errSSHHostKeyRevoked    = errors.New("SSH host key revoked (known_hosts @revoked)")
	errSSHHostKeyUnreadable = errors.New("SSH known_hosts unreadable")
)

// sshHostKeyPromptError carries the first-use fingerprint a user must approve,
// plus the public key itself so accepting can pin it without another dial.
type sshHostKeyPromptError struct {
	Address     string // [host]:port the host key callback saw
	Fingerprint string // SHA256:... OpenSSH fingerprint
	KeyType     string // e.g. ssh-ed25519
	Key         ssh.PublicKey
	err         error // original knownhosts error
}

func (e *sshHostKeyPromptError) Error() string {
	return tr("未知 SSH 主机密钥，需确认指纹") + " (" + e.Address + ", " + e.Fingerprint + ")"
}

func (e *sshHostKeyPromptError) Unwrap() error { return e.err }

// sshKnownHostsPath returns the profile's known_hosts path.
func sshKnownHostsPath() (string, error) {
	dir, err := profileDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, sshKnownHostsFile), nil
}

// ensureKnownHostsFile creates an empty 0600 file if none exists yet, because
// knownhosts.New only accepts existing files.
func ensureKnownHostsFile(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	return f.Close()
}

// sshHostKeyCallback builds the known_hosts verification callback for one
// bastion. acceptHook, when non-nil, is called instead of returning
// *sshHostKeyPromptError for an unknown host (used by the real SSH wire test
// to approve a host programmatically against a temp known_hosts).
func sshHostKeyCallback(acceptHook func(address string, key ssh.PublicKey) error) (ssh.HostKeyCallback, error) {
	path, err := sshKnownHostsPath()
	if err != nil {
		return nil, err
	}
	if err := ensureKnownHostsFile(path); err != nil {
		return nil, err
	}
	// Parse it once before the dial as well: a pin file nobody can read stops
	// the tunnel here, not after a handshake with a host no pin can vouch for.
	if _, err := knownhosts.New(path); err != nil {
		return nil, unreadableKnownHosts(path, err)
	}
	// Re-read the file on every call: prompt-accept appends a line between
	// attempts and the retry must see it, and an operator editing the file by
	// hand should not need a restart.
	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		cb, err := knownhosts.New(path)
		if err != nil {
			return unreadableKnownHosts(path, err)
		}
		err = cb(hostname, remote, key)
		if err == nil {
			return nil
		}
		var keyErr *knownhosts.KeyError
		var revokedErr *knownhosts.RevokedError
		switch {
		case errors.As(err, &revokedErr):
			return fmt.Errorf("%w: %v", errSSHHostKeyRevoked, err)
		case errors.As(err, &keyErr) && len(keyErr.Want) == 0:
			// Unknown host: ask, never auto-accept.
			if acceptHook != nil {
				return acceptHook(hostname, key)
			}
			return &sshHostKeyPromptError{
				Address:     normalizeHostKeyAddr(hostname, remote),
				Fingerprint: ssh.FingerprintSHA256(key),
				KeyType:     key.Type(),
				Key:         key,
				err:         err,
			}
		default:
			// Key mismatch or other knownhosts failure: fail closed.
			return fmt.Errorf("%w (%s)：%s", errSSHHostKeyMismatch, normalizeHostKeyAddr(hostname, remote), hostKeyMismatchDetail(err, key))
		}
	}, nil
}

// unreadableKnownHosts is the failure for a pin file that cannot be read or
// parsed. A pin list nobody can check is not verification, so the tunnel is
// not started.
func unreadableKnownHosts(path string, err error) error {
	return fmt.Errorf("%w (%s): %w", errSSHHostKeyUnreadable, path, err)
}

// hostKeyMismatchDetail names the key on file and the key the server offered,
// so a person can tell a reinstalled bastion from an interception by checking
// both against what the administrator published.
func hostKeyMismatchDetail(err error, offered ssh.PublicKey) string {
	var keyErr *knownhosts.KeyError
	if !errors.As(err, &keyErr) || len(keyErr.Want) == 0 || offered == nil {
		return err.Error()
	}
	var pinned []string
	for _, want := range keyErr.Want {
		if want.Key != nil {
			pinned = append(pinned, ssh.FingerprintSHA256(want.Key))
		}
	}
	if len(pinned) == 0 {
		return err.Error()
	}
	return fmt.Sprintf(tr("记录的指纹是 %s，服务器现在提供的是 %s"), strings.Join(pinned, ", "), ssh.FingerprintSHA256(offered))
}

// normalizeHostKeyAddr returns a host:port string usable both for display and
// for knownhosts.Line / verification.
func normalizeHostKeyAddr(hostname string, remote net.Addr) string {
	if _, _, err := net.SplitHostPort(hostname); err == nil {
		return hostname
	}
	if remote != nil {
		if _, p, err := net.SplitHostPort(remote.String()); err == nil && p != "" {
			// Prefer the configured hostname with the dialed port.
			return net.JoinHostPort(strings.Trim(hostname, "[]"), p)
		}
	}
	return net.JoinHostPort(strings.Trim(hostname, "[]"), "22")
}

// recordSSHKnownHost appends the approved key for address to known_hosts and
// verifies it reads back through knownhosts before returning (铁律一).
func recordSSHKnownHost(address string, key ssh.PublicKey) error {
	path, err := sshKnownHostsPath()
	if err != nil {
		return err
	}
	if err := ensureKnownHostsFile(path); err != nil {
		return err
	}
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf(tr("known_hosts 地址无效 %q: %w"), address, err)
	}
	host = strings.Trim(host, "[]")
	// knownhosts.Line("host:port") normalizes port 22 to bare "host" and other
	// ports to "[host]:port", matching OpenSSH's own format.
	line := knownhosts.Line([]string{net.JoinHostPort(host, port)}, key)
	existing, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	prefix := ""
	if len(existing) > 0 && existing[len(existing)-1] != '\n' {
		prefix = "\n"
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.WriteString(prefix + line + "\n")
	cerr := f.Close()
	if werr != nil {
		return werr
	}
	if cerr != nil {
		return cerr
	}
	cb, err := knownhosts.New(path)
	if err != nil {
		return err
	}
	dialAddr := net.JoinHostPort(host, port)
	return cb(dialAddr, &sshNetAddr{network: "tcp", addr: dialAddr}, key)
}

type sshNetAddr struct{ network, addr string }

func (a *sshNetAddr) Network() string { return a.network }
func (a *sshNetAddr) String() string  { return a.addr }

// --- model state and prompt dialog ---

// sshPendingHostKey holds a first-use fingerprint awaiting the user's choice.
type sshPendingHostKey struct {
	err  *sshHostKeyPromptError
	key  connectKey // exact key that hit the unknown host (re-armed on accept)
	test bool       // true = retry testConnection probe; false = connectKey
}

// handleSSHHostKeyError routes a connect/test failure on the window thread:
// an unknown host key opens the confirmation modal and returns true; any other
// error returns false so the caller renders its normal error path.
func (m *model) handleSSHHostKeyError(err error, key connectKey, isTest bool) bool {
	var prompt *sshHostKeyPromptError
	if !errors.As(err, &prompt) {
		return false
	}
	m.sshPendingHostKey = &sshPendingHostKey{err: prompt, key: key, test: isTest}
	m.requestRepaint()
	return true
}

func (m *model) sshDenyHostKey() {
	m.sshPendingHostKey = nil
	m.requestRepaint()
}

// sshAcceptPendingHostKey writes the key and re-arms the pending connect/test.
func (m *model) sshAcceptPendingHostKey() {
	p := m.sshPendingHostKey
	m.sshPendingHostKey = nil
	if p == nil || p.err.Key == nil {
		return
	}
	if err := recordSSHKnownHost(p.err.Address, p.err.Key); err != nil {
		m.toast.Show(tr("写入 known_hosts 失败"), err.Error(), ui.ToastError)
		m.requestRepaint()
		return
	}
	m.gen++
	k := p.key
	k.gen = m.gen
	if p.test {
		m.testGen = m.gen
		m.testConnKey = k
		m.testing = true
		m.dialogErr = ""
	} else {
		m.connectKey = k
	}
	m.requestRepaint()
}

// sshHostKeyDialog is the first-use fingerprint confirmation modal. Dismissal
// (Esc, scrim, close button) is treated as refusal: nothing written, nothing
// re-armed.
func (m *model) sshHostKeyDialog(c ui.C) {
	if m.sshPendingHostKey == nil {
		return
	}
	open := true
	ui.Modal(c, &open, tr("确认 SSH 主机密钥"), func() {
		p := m.sshPendingHostKey
		if p == nil {
			return
		}
		ui.Column(c).FillWidth().Gap(10).Children(func() {
			ui.Text(c, fmt.Sprintf(tr("主机 %s 不在 known_hosts 中。首次连接请核对指纹后再信任："), p.err.Address)).FontSize(12)
			ui.Column(c).FillWidth().Pad(8).Gap(4).Background(c.Theme().Card).Radius(6).Children(func() {
				ui.Text(c, p.err.KeyType).FontSize(11).Muted()
				ui.Text(c, p.err.Fingerprint).FontSize(11).Mono()
			})
			ui.Text(c, tr("信任后会写入配置目录的 known_hosts，之后不再询问；若指纹与预期不符，请点取消并检查是否遭遇中间人攻击。")).FontSize(10).Muted()
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, tr("取消")).Outline().Clicked() {
				c.After(func() { m.sshDenyHostKey() })
			}
			if ui.Button(c, tr("信任并继续")).Destructive().Clicked() {
				c.After(func() { m.sshAcceptPendingHostKey() })
			}
		})
	})
	if !open {
		m.sshPendingHostKey = nil
		m.requestRepaint()
	}
}
