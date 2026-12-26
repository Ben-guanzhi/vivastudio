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
// Auth: password, private key file (OpenSSH PEM) or SSH Agent. Host key
// verification uses <profileDir>/known_hosts (sshknownhosts.go): pre-seeded
// keys pass silently, unknown hosts prompt with their SHA256 fingerprint
// before any auth runs, and a changed key is refused outright.

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// sshTunnel is one live local forward. Close tears down everything it
// spawned: the listener, every copied stream and the SSH client itself.
type sshTunnel struct {
	localAddr string // 127.0.0.1:<port>, the address the DB client dials

	mu        sync.Mutex
	client    *ssh.Client
	listener  net.Listener
	agentConn io.Closer
	closed    bool
	wg        sync.WaitGroup
}

// sshTunnelConfig is the profile's SSH settings, separated so the tests can
// build a tunnel description without a full connProfile.
type sshTunnelConfig struct {
	Host    string
	Port    int
	User    string
	Auth    string // "password" | "key" | "agent"
	Motto   string // password (when Auth == "password")
	KeyPath string // private key file (when Auth == "key")
	// AgentSocket names the agent to use when Auth == "agent". Empty means
	// the platform default: $SSH_AUTH_SOCK on Unix-like systems, the
	// OpenSSH agent named pipe on Windows. "tcp://host:port" points at an
	// agent reachable over TCP (useful for a forwarded agent).
	AgentSocket string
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
	auth, agentConn, err := sshAuthMethod(cfg)
	if err != nil {
		return nil, err
	}
	hkcb, err := sshHostKeyCallback(nil)
	if err != nil {
		if agentConn != nil {
			_ = agentConn.Close()
		}
		return nil, err
	}
	client, err := ssh.Dial("tcp", net.JoinHostPort(cfg.Host, strconv.Itoa(port)), &ssh.ClientConfig{
		User: cfg.User,
		Auth: []ssh.AuthMethod{auth},
		// known_hosts pin: unknown hosts return *sshHostKeyPromptError before
		// auth, key changes are refused outright (sshknownhosts.go).
		HostKeyCallback: hkcb,
		Timeout:         sshTimeout,
	})
	if err != nil {
		if agentConn != nil {
			_ = agentConn.Close()
		}
		return nil, fmt.Errorf("SSH 连接 %s：%w", cfg.Host, err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		_ = client.Close()
		if agentConn != nil {
			_ = agentConn.Close()
		}
		return nil, fmt.Errorf("SSH 本地监听：%w", err)
	}
	t := &sshTunnel{
		localAddr: listener.Addr().String(),
		client:    client,
		listener:  listener,
		agentConn: agentConn,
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
	agentConn := t.agentConn
	t.mu.Unlock()
	if listener != nil {
		_ = listener.Close()
	}
	if client != nil {
		_ = client.Close()
	}
	if agentConn != nil {
		_ = agentConn.Close()
	}
	t.wg.Wait()
}

// sshAuthMethod builds the SSH auth from the profile's choice: password, a
// private key file read from disk, or the platform's SSH agent. A missing
// key file is a clear error here, not a mysterious "permission denied" from
// the server.
//
// The agent path returns a closer: the signers call back into the agent when
// the server asks for a signature, so the connection must outlive the dial.
// The caller keeps it on the tunnel and closes it with everything else.
func sshAuthMethod(cfg sshTunnelConfig) (ssh.AuthMethod, io.Closer, error) {
	switch cfg.Auth {
	case "key":
		if cfg.KeyPath == "" {
			return nil, nil, fmt.Errorf("SSH 私钥路径未填")
		}
		pem, err := os.ReadFile(cfg.KeyPath)
		if err != nil {
			return nil, nil, fmt.Errorf("读取 SSH 私钥：%w", err)
		}
		signer, err := ssh.ParsePrivateKey(pem)
		if err != nil {
			return nil, nil, fmt.Errorf("解析 SSH 私钥：%w", err)
		}
		return ssh.PublicKeys(signer), nil, nil
	case "agent":
		signers, closer, err := sshAgentSigners(cfg.AgentSocket)
		if err != nil {
			return nil, nil, err
		}
		return ssh.PublicKeys(signers...), closer, nil
	default: // "password"
		return ssh.Password(cfg.Motto), nil, nil
	}
}

// sshAgentSigners connects to the agent and returns its identities. The
// closer must outlive the dial: the signers call back into the agent when
// the server asks for a signature.
func sshAgentSigners(socket string) ([]ssh.Signer, io.Closer, error) {
	conn, err := dialSSHAgent(socket)
	if err != nil {
		return nil, nil, err
	}
	signers, err := agent.NewClient(conn).Signers()
	if err != nil {
		_ = conn.Close()
		return nil, nil, fmt.Errorf("读取 SSH agent 身份：%w", err)
	}
	if len(signers) == 0 {
		_ = conn.Close()
		return nil, nil, fmt.Errorf("SSH agent 里没有可用身份：先 ssh-add 载入私钥")
	}
	return signers, conn, nil
}

// agentNamedPipe is the Windows OpenSSH agent's named pipe. Windows 10 and
// later ship the agent as a service listening there; Pageant is a different
// protocol and is not reached by this path.
const agentNamedPipe = `\\.\pipe\openssh-ssh-agent`

// dialSSHAgent connects to an SSH agent. An explicit socket wins; otherwise
// the platform default is used. "tcp://" is accepted so an agent forwarded
// over the network (or a test's in-process agent) can be addressed the same
// way as a local one.
func dialSSHAgent(socket string) (net.Conn, error) {
	spec := strings.TrimSpace(socket)
	if spec == "" {
		if env := strings.TrimSpace(os.Getenv("SSH_AUTH_SOCK")); env != "" {
			spec = env
		} else if runtime.GOOS == "windows" {
			return openWindowsPipe(agentNamedPipe)
		} else {
			return nil, fmt.Errorf("找不到 SSH agent：设置 SSH_AUTH_SOCK 或指定 agent 路径")
		}
	}
	if rest, ok := strings.CutPrefix(spec, "tcp://"); ok {
		conn, err := net.DialTimeout("tcp", rest, sshTimeout)
		if err != nil {
			return nil, fmt.Errorf("连接 SSH agent %s：%w", rest, err)
		}
		return conn, nil
	}
	if strings.HasPrefix(spec, `\\.\pipe\`) || (runtime.GOOS == "windows" && !strings.Contains(spec, "/")) {
		return openWindowsPipe(spec)
	}
	conn, err := net.DialTimeout("unix", spec, sshTimeout)
	if err != nil {
		return nil, fmt.Errorf("连接 SSH agent %s：%w", spec, err)
	}
	return conn, nil
}

// openWindowsPipe opens a Windows named pipe as a net.Conn. os.OpenFile maps
// to CreateFile, which is how the OpenSSH agent's pipe is reached; the pipe
// frame is byte-mode, so a plain file handle speaks the agent protocol.
func openWindowsPipe(path string) (net.Conn, error) {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return nil, fmt.Errorf("打开 SSH agent 管道 %s：%w", path, err)
	}
	return &pipeConn{File: f, name: path}, nil
}

// pipeConn adapts an *os.File over a Windows named pipe to net.Conn: the
// agent client only needs Read/Write/Close, and the deadline methods are
// no-ops on a pipe (the agent handshake is local and fast).
type pipeConn struct {
	*os.File
	name string
}

func (p *pipeConn) LocalAddr() net.Addr              { return pipeAddr(p.name) }
func (p *pipeConn) RemoteAddr() net.Addr             { return pipeAddr(p.name) }
func (p *pipeConn) SetDeadline(time.Time) error      { return nil }
func (p *pipeConn) SetReadDeadline(time.Time) error  { return nil }
func (p *pipeConn) SetWriteDeadline(time.Time) error { return nil }

// pipeAddr names a Windows pipe in the net.Addr shape.
type pipeAddr string

func (a pipeAddr) Network() string { return "pipe" }
func (a pipeAddr) String() string  { return string(a) }

// sshConfigOf extracts the tunnel settings from a profile. The database
// endpoint is the profile's own host/port — the address the bastion dials.
func sshConfigOf(p connProfile, sshPassword string) sshTunnelConfig {
	return sshTunnelConfig{
		Host: p.SSHHost, Port: p.SSHPort, User: p.SSHUser,
		Auth: p.SSHAuth, Motto: sshPassword, KeyPath: p.SSHKeyPath,
		AgentSocket: p.SSHAgentSocket,
		RemoteHost:  p.Host, RemotePort: p.Port,
	}
}

// sshAuthChoices is the dialog's SSH auth selector: password first (the
// common case), then a private key file, then the platform agent.
func sshAuthChoices() []string { return []string{"password", "key", "agent"} }

func sshAuthLabel(kind string) string {
	switch kind {
	case "key":
		return tr("私钥文件")
	case "agent":
		return tr("SSH Agent")
	}
	return tr("密码")
}
