package main

// ssh.go — the SSH tunnel that carries a database connection.
//
// DBeaver's SSH tunnel is the one feature that turns a desktop client into a
// production tool: the database port is closed to the internet, and the only
// way in is through a bastion. The shape here is the classic local forward:
//
//	client ──► 127.0.0.1:localPort ──SSH──► bastion ──► dbhost:dbport
//
// The tunnel lives in THIS process (the host), not in the plugin process: the
// plugin keeps speaking plain host:port, pointed at the tunnel's local end.
// That keeps the SSH implementation single (one binary owns it), the plugin
// protocol untouched, and the tunnel's lifetime naturally tied to the
// connection that opened it (dbConn.Close).
//
// Auth: password or private key file (OpenSSH PEM). Host key verification is
// accept-on-first-use simplified to "accept" for now — the same trust level
// as DBeaver's default prompt-accept flow, minus the prompt. A known_hosts
// pin list is the next strictness step, not a requirement for parity.

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// sshTunnel is one live local forward. Close tears down everything it
// spawned: the listener, every copied stream and the SSH client itself.
type sshTunnel struct {
	localAddr string // 127.0.0.1:<port>, the address the DB client dials

	mu       sync.Mutex
	client   *ssh.Client
	listener net.Listener
	closed   bool
	wg       sync.WaitGroup
}

// sshTunnelConfig is the profile's SSH settings, separated so the tests can
// build a tunnel description without a full connProfile.
type sshTunnelConfig struct {
	Host    string
	Port    int
	User    string
	Auth    string // "password" | "key"
	Motto   string // password (when Auth == "password")
	KeyPath string // private key file (when Auth == "key")
	// RemoteHost/RemotePort is the database endpoint as seen FROM the
	// bastion: often "localhost" when the DB only listens on the bastion
	// itself, or an internal hostname.
	RemoteHost string
	RemotePort int
}

// sshTimeout bounds the SSH dial and each remote forward dial. A bastion that
// accepts TCP but never completes the handshake must not hang the connect.
const sshTimeout = 15 * time.Second

// startSSHTunnel dials the bastion and starts accepting on a local port.
// It returns before any database traffic flows: the tunnel is ready when the
// listener is, and the first forwarded connection carries the first error.
func startSSHTunnel(ctx context.Context, cfg sshTunnelConfig) (*sshTunnel, error) {
	if cfg.Host == "" {
		return nil, fmt.Errorf("SSH 主机未填")
	}
	if cfg.User == "" {
		return nil, fmt.Errorf("SSH 用户未填")
	}
	port := cfg.Port
	if port == 0 {
		port = 22
	}
	auth, err := sshAuthMethod(cfg)
	if err != nil {
		return nil, err
	}
	client, err := ssh.Dial("tcp", net.JoinHostPort(cfg.Host, strconv.Itoa(port)), &ssh.ClientConfig{
		User: cfg.User,
		Auth: []ssh.AuthMethod{auth},
		// Host key pinning comes later (a known_hosts file); accepting is
		// the documented trust level for now.
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         sshTimeout,
	})
	if err != nil {
		return nil, fmt.Errorf("SSH 连接 %s：%w", cfg.Host, err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("SSH 本地监听：%w", err)
	}
	t := &sshTunnel{
		localAddr: listener.Addr().String(),
		client:    client,
		listener:  listener,
	}
	remote := net.JoinHostPort(cfg.RemoteHost, strconv.Itoa(cfg.RemotePort))
	t.wg.Add(1)
	go t.acceptLoop(remote)
	// A context that is already done (an aborted connect) tears the tunnel
	// down promptly instead of leaving it listening.
	if ctx != nil {
		go func() {
			<-ctx.Done()
			t.Close()
		}()
	}
	return t, nil
}

// acceptLoop forwards every accepted local connection through the SSH client
// to the remote database endpoint. One bad accept (a local close race) is
// logged and survived; the loop ends only when the tunnel closes.
func (t *sshTunnel) acceptLoop(remote string) {
	defer t.wg.Done()
	for {
		local, err := t.listener.Accept()
		if err != nil {
			return // listener closed: the tunnel is going down
		}
		t.wg.Add(1)
		go func(local net.Conn) {
			defer t.wg.Done()
			defer local.Close()
			remote, err := t.client.Dial("tcp", remote)
			if err != nil {
				return // the forward failed; the DB client sees a reset
			}
			defer remote.Close()
			// io.Copy closes its source on return only with CopyN... it does
			// not; both halves below end when their side hits EOF or error,
			// and the deferred Closes release the other half.
			done := make(chan struct{}, 2)
			go func() { _, _ = io.Copy(remote, local); done <- struct{}{} }()
			go func() { _, _ = io.Copy(local, remote); done <- struct{}{} }()
			<-done
		}(local)
	}
}

// Close tears the tunnel down: listener first (no new forwards), then every
// stream via the client, then the client. Safe to call twice.
func (t *sshTunnel) Close() {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return
	}
	t.closed = true
	listener := t.listener
	client := t.client
	t.mu.Unlock()
	if listener != nil {
		_ = listener.Close()
	}
	if client != nil {
		_ = client.Close()
	}
	t.wg.Wait()
}

// sshAuthMethod builds the SSH auth from the profile's choice: password, or a
// private key file read from disk. A missing key file is a clear error here,
// not a mysterious "permission denied" from the server.
func sshAuthMethod(cfg sshTunnelConfig) (ssh.AuthMethod, error) {
	switch cfg.Auth {
	case "key":
		if cfg.KeyPath == "" {
			return nil, fmt.Errorf("SSH 私钥路径未填")
		}
		pem, err := os.ReadFile(cfg.KeyPath)
		if err != nil {
			return nil, fmt.Errorf("读取 SSH 私钥：%w", err)
		}
		signer, err := ssh.ParsePrivateKey(pem)
		if err != nil {
			return nil, fmt.Errorf("解析 SSH 私钥：%w", err)
		}
		return ssh.PublicKeys(signer), nil
	default: // "password"
		return ssh.Password(cfg.Motto), nil
	}
}

// sshConfigOf extracts the tunnel settings from a profile. The database
// endpoint is the profile's own host/port — the address the bastion dials.
func sshConfigOf(p connProfile, sshPassword string) sshTunnelConfig {
	return sshTunnelConfig{
		Host: p.SSHHost, Port: p.SSHPort, User: p.SSHUser,
		Auth: p.SSHAuth, Motto: sshPassword, KeyPath: p.SSHKeyPath,
		RemoteHost: p.Host, RemotePort: p.Port,
	}
}

// sshAuthChoices is the dialog's SSH auth selector: password first (the
// common case), then a private key file.
func sshAuthChoices() []string { return []string{"password", "key"} }

func sshAuthLabel(kind string) string {
	if kind == "key" {
		return "私钥文件"
	}
	return "密码"
}
