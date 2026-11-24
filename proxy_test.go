package main

// proxy_test.go — the proxy tunnel, verified end-to-end against a real
// in-process proxy. The tunnel is only useful if it actually carries bytes
// through the proxy, so the tests speak the server side of both protocols
// and check that a connection dialed at the tunnel's local end reaches the
// target.

import (
	"bufio"
	"context"
	"encoding/base64"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// testTarget is a tiny TCP echo server the proxy forwards to.
func testTarget(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("target listen: %v", err)
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				buf := make([]byte, 1024)
				for {
					n, err := c.Read(buf)
					if n > 0 {
						_, _ = c.Write(buf[:n])
					}
					if err != nil {
						return
					}
				}
			}(conn)
		}
	}()
	t.Cleanup(func() { _ = ln.Close() })
	return ln.Addr().String()
}

// socks5Server is a minimal RFC 1928/1929 server: it accepts one greeting,
// one optional auth, one CONNECT, then pumps the proxied stream.
func socks5Server(t *testing.T, wantAuth bool, authUser, authPass string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("socks5 listen: %v", err)
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				handleSocks5(c, wantAuth, authUser, authPass)
			}(conn)
		}
	}()
	t.Cleanup(func() { _ = ln.Close() })
	return ln.Addr().String()
}

func handleSocks5(c net.Conn, wantAuth bool, authUser, authPass string) {
	hdr := make([]byte, 2)
	if _, err := io.ReadFull(c, hdr); err != nil {
		return
	}
	if hdr[0] != 0x05 {
		return
	}
	methods := make([]byte, int(hdr[1]))
	if _, err := io.ReadFull(c, methods); err != nil {
		return
	}
	method := byte(0xff)
	if wantAuth {
		method = 0x02
	} else if len(methods) > 0 && methods[0] == 0x00 {
		method = 0x00
	}
	if _, err := c.Write([]byte{0x05, method}); err != nil {
		return
	}
	if method == 0x02 {
		au := make([]byte, 2)
		if _, err := io.ReadFull(c, au); err != nil {
			return
		}
		if au[0] != 0x01 {
			return
		}
		u := make([]byte, int(au[1]))
		if _, err := io.ReadFull(c, u); err != nil {
			return
		}
		pl := make([]byte, 1)
		if _, err := io.ReadFull(c, pl); err != nil {
			return
		}
		p := make([]byte, int(pl[0]))
		if _, err := io.ReadFull(c, p); err != nil {
			return
		}
		if string(u) != authUser || string(p) != authPass {
			_, _ = c.Write([]byte{0x01, 0x01})
			return
		}
		_, _ = c.Write([]byte{0x01, 0x00})
	}
	req := make([]byte, 4)
	if _, err := io.ReadFull(c, req); err != nil {
		return
	}
	if req[1] != 0x01 {
		return // only CONNECT
	}
	var host string
	switch req[3] {
	case 0x01: // IPv4
		b := make([]byte, 4)
		_, _ = io.ReadFull(c, b)
		host = net.IP(b).String()
	case 0x03: // domain
		dl := make([]byte, 1)
		_, _ = io.ReadFull(c, dl)
		b := make([]byte, int(dl[0]))
		_, _ = io.ReadFull(c, b)
		host = string(b)
	case 0x04:
		return
	default:
		return
	}
	pb := make([]byte, 2)
	_, _ = io.ReadFull(c, pb)
	port := int(pb[0])<<8 | int(pb[1])
	up, err := net.Dial("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		_, _ = c.Write([]byte{0x05, 0x01, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}
	defer up.Close()
	_, _ = c.Write([]byte{0x05, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
	// Pump both directions at once. Each pump ends when its source hits
	// EOF; the client half-closes its write side, which propagates through
	// the production tunnel to the proxy and to the echo.
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); _, _ = io.Copy(up, c) }()
	go func() { defer wg.Done(); _, _ = io.Copy(c, up) }()
	wg.Wait()
}

// httpProxyServer is a minimal HTTP CONNECT proxy: parses the request line,
// optionally checks basic auth, dials the target and pumps.
func httpProxyServer(t *testing.T, wantAuth bool, authUser, authPass string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("http listen: %v", err)
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				handleHTTPProxy(c, wantAuth, authUser, authPass)
			}(conn)
		}
	}()
	t.Cleanup(func() { _ = ln.Close() })
	return ln.Addr().String()
}

func handleHTTPProxy(c net.Conn, wantAuth bool, authUser, authPass string) {
	br := bufio.NewReader(c)
	line, err := br.ReadString('\n')
	if err != nil {
		return
	}
	parts := strings.Fields(line)
	if len(parts) < 2 || parts[0] != "CONNECT" {
		return
	}
	target := parts[1]
	for {
		hl, err := br.ReadString('\n')
		if err != nil {
			return
		}
		if strings.TrimSpace(hl) == "" {
			break
		}
		lower := strings.ToLower(hl)
		if wantAuth && strings.HasPrefix(lower, "proxy-authorization: basic ") {
			decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(hl[len("proxy-authorization: basic "):]))
			if err != nil || string(decoded) != authUser+":"+authPass {
				_, _ = c.Write([]byte("HTTP/1.1 407 Proxy Authentication Required\r\n\r\n"))
				return
			}
		}
	}
	up, err := net.Dial("tcp", target)
	if err != nil {
		_, _ = c.Write([]byte("HTTP/1.1 502 Bad Gateway\r\n\r\n"))
		return
	}
	defer up.Close()
	_, _ = c.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\n"))
	// Pump both directions at once: a request/response stream (like a
	// database) must not depend on one side closing to let the other flow.
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(up, br); done <- struct{}{} }()
	go func() { _, _ = io.Copy(c, up); done <- struct{}{} }()
	<-done
	<-done
}

// TestProxyTunnelSocks5 forwards through a real SOCKS5 proxy.
func TestProxyTunnelSocks5(t *testing.T) {
	target := testTarget(t)
	_, tgtPort, _ := net.SplitHostPort(target)
	proxy := socks5Server(t, false, "", "")
	_, proxyPort, _ := net.SplitHostPort(proxy)

	tun, err := startProxyTunnel(context.Background(), proxyTunnelConfig{
		Type: proxyTypeSocks5, Host: "127.0.0.1", Port: portOf(proxyPort),
		RemoteHost: "127.0.0.1", RemotePort: portOf(tgtPort),
	})
	if err != nil {
		t.Fatalf("startProxyTunnel: %v", err)
	}
	defer tun.Close()

	conn, err := net.Dial("tcp", tun.localAddr)
	if err != nil {
		t.Fatalf("dial local: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatalf("write: %v", err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Fatalf("read echo: %v", err)
	}
	if string(buf) != "ping" {
		t.Fatalf("echo = %q", buf)
	}
}

// TestProxyTunnelSocks5WithAuth exercises the RFC 1929 username/password
// authentication path.
func TestProxyTunnelSocks5WithAuth(t *testing.T) {
	target := testTarget(t)
	_, tgtPort, _ := net.SplitHostPort(target)
	proxy := socks5Server(t, true, "alice", "wonderland")
	_, proxyPort, _ := net.SplitHostPort(proxy)

	tun, err := startProxyTunnel(context.Background(), proxyTunnelConfig{
		Type: proxyTypeSocks5, Host: "127.0.0.1", Port: portOf(proxyPort),
		User: "alice", Pass: "wonderland",
		RemoteHost: "127.0.0.1", RemotePort: portOf(tgtPort),
	})
	if err != nil {
		t.Fatalf("startProxyTunnel: %v", err)
	}
	defer tun.Close()

	conn, err := net.Dial("tcp", tun.localAddr)
	if err != nil {
		t.Fatalf("dial local: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Write([]byte("hi")); err != nil {
		t.Fatalf("write: %v", err)
	}
	buf := make([]byte, 2)
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Fatalf("read echo: %v", err)
	}
	if string(buf) != "hi" {
		t.Fatalf("echo = %q", buf)
	}
}

// TestProxyTunnelHTTP forwards through a real HTTP CONNECT proxy.
func TestProxyTunnelHTTP(t *testing.T) {
	target := testTarget(t)
	_, tgtPort, _ := net.SplitHostPort(target)
	proxy := httpProxyServer(t, false, "", "")
	_, proxyPort, _ := net.SplitHostPort(proxy)

	tun, err := startProxyTunnel(context.Background(), proxyTunnelConfig{
		Type: proxyTypeHTTP, Host: "127.0.0.1", Port: portOf(proxyPort),
		RemoteHost: "127.0.0.1", RemotePort: portOf(tgtPort),
	})
	if err != nil {
		t.Fatalf("startProxyTunnel: %v", err)
	}
	defer tun.Close()

	conn, err := net.Dial("tcp", tun.localAddr)
	if err != nil {
		t.Fatalf("dial local: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Write([]byte("via-http")); err != nil {
		t.Fatalf("write: %v", err)
	}
	buf := make([]byte, 8)
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Fatalf("read echo: %v", err)
	}
	if string(buf) != "via-http" {
		t.Fatalf("echo = %q", buf)
	}
}

func TestStartProxyTunnelValidation(t *testing.T) {
	ctx := context.Background()
	if _, err := startProxyTunnel(ctx, proxyTunnelConfig{Type: proxyTypeSocks5, Port: 1080}); err == nil {
		t.Fatal("a missing proxy host was accepted")
	}
	if _, err := startProxyTunnel(ctx, proxyTunnelConfig{Host: "127.0.0.1", Port: 1080}); err == nil {
		t.Fatal("a missing proxy type was accepted")
	}
	if _, err := startProxyTunnel(ctx, proxyTunnelConfig{Type: "smtp", Host: "h", Port: 1080}); err == nil {
		t.Fatal("an unknown proxy type was accepted")
	}
	if _, err := startProxyTunnel(ctx, proxyTunnelConfig{Type: proxyTypeSocks5, Host: "h"}); err == nil {
		t.Fatal("a missing proxy port was accepted")
	}
}

func TestProxyTypeChoicesAndLabel(t *testing.T) {
	if got := proxyTypeChoices(); len(got) != 2 || got[0] != proxyTypeSocks5 || got[1] != proxyTypeHTTP {
		t.Fatalf("choices = %v", got)
	}
	if got := proxyTypeLabel(proxyTypeHTTP); got != "HTTP" {
		t.Fatalf("http label = %q", got)
	}
	if got := proxyTypeLabel(proxyTypeSocks5); got != "SOCKS5" {
		t.Fatalf("socks5 label = %q", got)
	}
}

func portOf(s string) int {
	v, _ := strconv.Atoi(s)
	return v
}
