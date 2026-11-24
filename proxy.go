package main

// proxy.go — the connection proxy that carries a database connection.
//
// DBeaver's proxy support lets a database client reach a database through an
// outbound SOCKS5 or HTTP proxy — a common setup where the database is on a
// network only reachable via a corporate proxy.
//
// The shape mirrors the SSH tunnel exactly: the host opens a LOCAL TCP
// listener that CONNECTs through the proxy to the database endpoint, and the
// plugin/driver points at the local end. Nothing in the plugin protocol or
// the drivers changes — every engine works, because the proxy is a host-side
// transport, not a driver feature:
//
//	plugin ──► 127.0.0.1:localPort ──proxy──► proxy:1080 ──► dbhost:dbport
//
// Both protocols are hand-rolled over net.Conn (no x/net dependency) so the
// handshake and the per-stream deadlines are explicit and testable.

import (
	"bufio"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

// proxyTypeSocks5 / proxyTypeHTTP are the two proxy protocols offered.
const (
	proxyTypeSocks5 = "socks5"
	proxyTypeHTTP   = "http"
)

// proxyTypeChoices is the Select's option list for the proxy type.
func proxyTypeChoices() []string { return []string{proxyTypeSocks5, proxyTypeHTTP} }

// proxyTypeLabel renders a proxy type for the dialog's Select.
func proxyTypeLabel(t string) string {
	if t == proxyTypeHTTP {
		return tr("HTTP")
	}
	return tr("SOCKS5")
}

// proxyTunnelConfig is the profile's proxy settings, separated so the tests
// can build a tunnel description without a full connProfile.
type proxyTunnelConfig struct {
	Type string // "socks5" | "http"
	Host string
	Port int
	User string
	Pass string
	// RemoteHost/RemotePort is the database endpoint as reached FROM the
	// proxy: the profile's own host/port (kept on the profile for display).
	RemoteHost string
	RemotePort int
}

// proxyTunnel is one live proxy local forward. Close tears down the
// listener, every forwarded stream and the proxied connections.
type proxyTunnel struct {
	localAddr string // 127.0.0.1:<port>, the address the DB client dials

	mu       sync.Mutex
	listener net.Listener
	conns    map[net.Conn]struct{}
	closed   bool
	wg       sync.WaitGroup
}

// proxyDialTimeout bounds the proxy handshake. A proxy that accepts TCP but
// never completes the CONNECT must not hang the database connect.
const proxyDialTimeout = 15 * time.Second

// startProxyTunnel opens a local listener that forwards through the proxy.
// It returns before any database traffic flows: the tunnel is ready when the
// listener is, and the first forwarded connection carries the first error.
func startProxyTunnel(ctx context.Context, cfg proxyTunnelConfig) (*proxyTunnel, error) {
	if cfg.Host == "" {
		return nil, fmt.Errorf("代理主机未填")
	}
	if cfg.Type != proxyTypeSocks5 && cfg.Type != proxyTypeHTTP {
		return nil, fmt.Errorf("代理类型 %q 不支持（支持 socks5 / http）", cfg.Type)
	}
	if cfg.Port == 0 {
		// A proxy port is required for both protocols: unlike SSH there is
		// no conventional default.
		return nil, fmt.Errorf("代理端口未填")
	}
	proxyAddr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("本地代理监听失败：%w", err)
	}
	t := &proxyTunnel{
		localAddr: ln.Addr().String(),
		listener:  ln,
		conns:     map[net.Conn]struct{}{},
	}
	go t.acceptLoop(ctx, proxyAddr, cfg)
	return t, nil
}

// acceptLoop serves every local connection: dial through the proxy, then
// pump bytes both ways until either side closes.
func (t *proxyTunnel) acceptLoop(ctx context.Context, proxyAddr string, cfg proxyTunnelConfig) {
	for {
		ln := t.listener
		conn, err := ln.Accept()
		if err != nil {
			return // closed
		}
		t.register(conn)
		t.wg.Add(1)
		go func() {
			defer t.wg.Done()
			defer t.unregister(conn)
			t.forward(ctx, conn, proxyAddr, cfg)
		}()
	}
}

// register/unregister track a live local connection so Close can release it.
func (t *proxyTunnel) register(c net.Conn) {
	t.mu.Lock()
	t.conns[c] = struct{}{}
	t.mu.Unlock()
}

func (t *proxyTunnel) unregister(c net.Conn) {
	t.mu.Lock()
	delete(t.conns, c)
	t.mu.Unlock()
}

// forward dials through the proxy to the remote endpoint and pipes bytes
// until either end closes.
func (t *proxyTunnel) forward(ctx context.Context, local net.Conn, proxyAddr string, cfg proxyTunnelConfig) {
	defer local.Close()
	remote, err := dialProxy(proxyAddr, cfg, proxyDialTimeout)
	if err != nil {
		return
	}
	defer remote.Close()
	// Register the proxied side too: Close must release it, otherwise the
	// return pump waits for its EOF while the remote is only closed after
	// the pumps finish — a deadlock that holds Close forever.
	t.register(remote)
	defer t.unregister(remote)

	var pump sync.WaitGroup
	pump.Add(2)
	go func() {
		defer pump.Done()
		_, _ = io.Copy(remote, local)
		closeWrite(remote)
	}()
	go func() {
		defer pump.Done()
		_, _ = io.Copy(local, remote)
	}()
	pump.Wait()
}

// closeWrite half-closes the outbound stream where the stack allows it, so
// the peer sees the end-of-write without waiting for our close.
func closeWrite(c net.Conn) {
	if tc, ok := c.(*net.TCPConn); ok {
		_ = tc.CloseWrite()
	}
}

// dialProxy establishes a connection through the proxy to the configured
// remote endpoint, speaking the proxy protocol handshake.
func dialProxy(proxyAddr string, cfg proxyTunnelConfig, timeout time.Duration) (net.Conn, error) {
	proxy, err := net.DialTimeout("tcp", proxyAddr, timeout)
	if err != nil {
		return nil, fmt.Errorf("连接代理 %s 失败：%w", proxyAddr, err)
	}
	_ = proxy.SetDeadline(time.Now().Add(timeout))
	conn, err := dialProxyHandshake(proxy, cfg)
	if err != nil {
		_ = proxy.Close()
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	return conn, nil
}

// dialProxyHandshake performs the protocol's CONNECT and returns the socket
// carrying the proxied stream (buffered for HTTP so leftover bytes survive).
func dialProxyHandshake(proxy net.Conn, cfg proxyTunnelConfig) (net.Conn, error) {
	if cfg.Type == proxyTypeSocks5 {
		if err := socks5Connect(proxy, cfg); err != nil {
			return nil, err
		}
		return proxy, nil
	}
	return httpConnect(proxy, cfg)
}

// socks5Connect speaks the SOCKS5 handshake: greeting with the auth
// method, optional username/password auth (RFC 1929), then the CONNECT
// request for the remote endpoint.
func socks5Connect(proxy net.Conn, cfg proxyTunnelConfig) error {
	methods := []byte{0x00} // no authentication
	if cfg.User != "" {
		methods = []byte{0x02} // username/password
	}
	greet := append([]byte{0x05, byte(len(methods))}, methods...)
	if _, err := proxy.Write(greet); err != nil {
		return fmt.Errorf("SOCKS5 greeting 失败：%w", err)
	}
	hdr := make([]byte, 2)
	if _, err := io.ReadFull(proxy, hdr); err != nil {
		return fmt.Errorf("SOCKS5 响应失败：%w", err)
	}
	if hdr[0] != 0x05 {
		return fmt.Errorf("SOCKS5 版本错误：%v", hdr[0])
	}
	accepted := false
	for _, m := range methods {
		if hdr[1] == m {
			accepted = true
			break
		}
	}
	if !accepted {
		return fmt.Errorf("SOCKS5 不接受认证方式：%v", hdr[1])
	}
	if cfg.User != "" {
		auth := []byte{0x01, byte(len(cfg.User))}
		auth = append(auth, []byte(cfg.User)...)
		auth = append(auth, byte(len(cfg.Pass)))
		auth = append(auth, []byte(cfg.Pass)...)
		if _, err := proxy.Write(auth); err != nil {
			return fmt.Errorf("SOCKS5 认证失败：%w", err)
		}
		ar := make([]byte, 2)
		if _, err := io.ReadFull(proxy, ar); err != nil {
			return fmt.Errorf("SOCKS5 认证响应失败：%w", err)
		}
		if ar[1] != 0x00 {
			return fmt.Errorf("SOCKS5 认证被拒绝")
		}
	}

	// CONNECT: ATYP 1 (IPv4) or 3 (hostname). Domain names are common for
	// corporate proxies, so the ATYP 3 form is supported.
	req := []byte{0x05, 0x01, 0x00} // ver, CONNECT, reserved
	switch {
	case net.ParseIP(cfg.RemoteHost) != nil:
		req = append(req, 0x01)
		req = append(req, net.ParseIP(cfg.RemoteHost).To4()...)
	case cfg.RemoteHost != "":
		req = append(req, 0x03, byte(len(cfg.RemoteHost)))
		req = append(req, []byte(cfg.RemoteHost)...)
	default:
		return fmt.Errorf("代理的远程主机未填")
	}
	req = append(req, byte(cfg.RemotePort>>8), byte(cfg.RemotePort))
	if _, err := proxy.Write(req); err != nil {
		return fmt.Errorf("SOCKS5 CONNECT 失败：%w", err)
	}
	rep := make([]byte, 4)
	if _, err := io.ReadFull(proxy, rep); err != nil {
		return fmt.Errorf("SOCKS5 连接响应失败：%w", err)
	}
	if rep[1] != 0x00 {
		return fmt.Errorf("SOCKS5 CONNECT 被拒绝（code %v）", rep[1])
	}
	// Consume the bound address the proxy returns.
	rest := 0
	switch rep[3] {
	case 0x01: // IPv4
		rest = 4
	case 0x03: // domain
		dlen := make([]byte, 1)
		if _, err := io.ReadFull(proxy, dlen); err != nil {
			return fmt.Errorf("SOCKS5 绑定地址失败：%w", err)
		}
		rest = int(dlen[0])
	case 0x04: // IPv6
		rest = 16
	default:
		return fmt.Errorf("SOCKS5 绑定地址类型错误：%v", rep[3])
	}
	if _, err := io.ReadFull(proxy, make([]byte, rest+2)); err != nil {
		return fmt.Errorf("SOCKS5 绑定地址失败：%w", err)
	}
	return nil
}

// httpConnect speaks HTTP CONNECT: a CONNECT request to the proxy naming
// the remote endpoint, with Proxy-Authorization when credentials are set.
// The response headers are consumed and the socket returned wrapped in a
// buffered reader so the proxied bytes that follow the header block are not
// discarded.
func httpConnect(proxy net.Conn, cfg proxyTunnelConfig) (net.Conn, error) {
	var req strings.Builder
	remote := net.JoinHostPort(cfg.RemoteHost, strconv.Itoa(cfg.RemotePort))
	req.WriteString("CONNECT " + remote + " HTTP/1.1\r\n")
	req.WriteString("Host: " + remote + "\r\n")
	if cfg.User != "" {
		auth := cfg.User + ":" + cfg.Pass
		req.WriteString("Proxy-Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte(auth)) + "\r\n")
	}
	req.WriteString("\r\n")
	if _, err := proxy.Write([]byte(req.String())); err != nil {
		return nil, fmt.Errorf("HTTP CONNECT 请求失败：%w", err)
	}
	br := bufio.NewReader(proxy)
	status, err := br.ReadString('\n')
	if err != nil {
		return nil, fmt.Errorf("HTTP CONNECT 响应失败：%w", err)
	}
	// A 2xx status means the tunnel is open. Any other code is a refusal.
	if !strings.HasPrefix(status, "HTTP/1.1 2") && !strings.HasPrefix(status, "HTTP/1.0 2") {
		return nil, fmt.Errorf("HTTP 代理拒绝 CONNECT：%s", firstLine(status))
	}
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return nil, fmt.Errorf("HTTP CONNECT 头读取失败：%w", err)
		}
		if strings.TrimSpace(line) == "" {
			break
		}
	}
	return &bufioConn{Conn: proxy, r: br}, nil
}

// bufioConn wraps a net.Conn so its Read comes from a buffered reader that
// has already consumed the CONNECT response headers. Write and the
// deadline pass through to the underlying connection; CloseWrite is
// forwarded so the half-close that ends an outbound stream reaches the
// proxy (without it, the server never sees end-of-write and the echo would
// never come back).
type bufioConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *bufioConn) Read(p []byte) (int, error) { return c.r.Read(p) }

func (c *bufioConn) CloseWrite() error {
	if tc, ok := c.Conn.(*net.TCPConn); ok {
		return tc.CloseWrite()
	}
	return nil
}

// Close tears down the listener and releases every forwarded stream so the
// pump goroutines can finish rather than blocking until the peer closes.
func (t *proxyTunnel) Close() {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return
	}
	t.closed = true
	ln := t.listener
	conns := make([]net.Conn, 0, len(t.conns))
	for c := range t.conns {
		conns = append(conns, c)
	}
	t.mu.Unlock()
	if ln != nil {
		_ = ln.Close()
	}
	for _, c := range conns {
		_ = c.Close()
	}
	t.wg.Wait()
}
