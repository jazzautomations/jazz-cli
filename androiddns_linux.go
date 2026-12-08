//go:build linux

package main

// Pure-Go binaries on Android cannot resolve DNS: Android has no
// /etc/resolv.conf, so Go falls back to loopback nameservers that do not
// exist. Android's libc resolves through netd's dnsproxyd unix socket instead.
// This installs a small net.Resolver.Dial bridge to that socket when — and
// only when — there is positive evidence that the process is on Android. The
// modern path uses the resnsend command (Android 10+), so queries keep the
// system policy: per-network DNS, VPN DNS and Private DNS. Protocol
// reference: Tailscale feature/androiddns (BSD-3-Clause); this is a small
// local implementation of the frozen Android dnsproxyd interface. The initial
// bridge intentionally requires resnsend, so it supports Android 10+; older
// releases fail no worse than the previous loopback resolver.

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
)

var androidDNSSocketPath = "/dev/socket/dnsproxyd"

func init() { androidDNSInstall() }

func androidDNSInstall() {
	if androidResolvConfExists() || !androidDNSOnAndroid() || !androidDNSAvailable() {
		return
	}
	net.DefaultResolver.PreferGo = true
	net.DefaultResolver.Dial = androidDNSDial
}

func androidResolvConfExists() bool {
	fi, err := os.Stat("/etc/resolv.conf")
	return err == nil && fi.Size() > 0
}

func androidDNSOnAndroid() bool {
	if runtime.GOOS == "android" {
		return true
	}
	_, err := os.Stat("/dev/__properties__")
	return err == nil
}

func androidDNSAvailable() bool {
	c, err := net.DialTimeout("unix", androidDNSSocketPath, 400*time.Millisecond)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

func androidDNSDial(ctx context.Context, network, address string) (net.Conn, error) {
	return &androidDNSConn{}, nil
}

// androidDNSConn is the stream side expected by Go's DNS resolver. Because it
// is not a net.PacketConn, writes and reads are TCP-framed DNS messages (a
// two-byte big-endian length before each message). Each complete query is
// answered through dnsproxyd on the first read.
type androidDNSConn struct {
	mu       sync.Mutex
	pending  []byte
	answer   []byte
	deadline time.Time
	closed   bool
}

var errAndroidDNSClosed = errors.New("androiddns: conexão fechada")

func (c *androidDNSConn) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return 0, errAndroidDNSClosed
	}
	c.pending = append(c.pending, p...)
	return len(p), nil
}

func (c *androidDNSConn) Read(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return 0, errAndroidDNSClosed
	}
	if len(c.answer) == 0 {
		if err := c.roundTripLocked(); err != nil {
			return 0, err
		}
	}
	n := copy(p, c.answer)
	c.answer = c.answer[n:]
	return n, nil
}

func (c *androidDNSConn) roundTripLocked() error {
	if len(c.pending) < 2 {
		return errors.New("androiddns: leitura sem query completa")
	}
	n := int(binary.BigEndian.Uint16(c.pending[:2]))
	if len(c.pending) < 2+n {
		return errors.New("androiddns: leitura com query incompleta")
	}
	q := append([]byte(nil), c.pending[2:2+n]...)
	c.pending = c.pending[2+n:]

	ctx := context.Background()
	cancel := func() {}
	if !c.deadline.IsZero() {
		ctx, cancel = context.WithDeadline(ctx, c.deadline)
	} else {
		ctx, cancel = context.WithTimeout(ctx, 5*time.Second)
	}
	ans, err := androidDNSQuery(ctx, q)
	cancel()
	if err != nil {
		return err
	}
	if len(ans) > 0xffff {
		return fmt.Errorf("androiddns: resposta grande demais (%d bytes)", len(ans))
	}
	c.answer = make([]byte, 2+len(ans))
	binary.BigEndian.PutUint16(c.answer[:2], uint16(len(ans)))
	copy(c.answer[2:], ans)
	return nil
}

func (c *androidDNSConn) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	return nil
}

func (c *androidDNSConn) LocalAddr() net.Addr  { return androidDNSAddr{} }
func (c *androidDNSConn) RemoteAddr() net.Addr { return androidDNSAddr{} }

func (c *androidDNSConn) SetDeadline(t time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.deadline = t
	return nil
}
func (c *androidDNSConn) SetReadDeadline(t time.Time) error  { return c.SetDeadline(t) }
func (c *androidDNSConn) SetWriteDeadline(t time.Time) error { return nil }

type androidDNSAddr struct{}

func (androidDNSAddr) Network() string { return "dnsproxyd" }
func (androidDNSAddr) String() string  { return "dnsproxyd" }

var androidDNSQuery = androidDNSQueryResNSend

func androidDNSQueryResNSend(ctx context.Context, msg []byte) ([]byte, error) {
	cmd := "resnsend 0 0 " + base64.StdEncoding.EncodeToString(msg)
	if len(cmd)+1 > 1024 {
		return nil, fmt.Errorf("androiddns: query de %d bytes não cabe no comando do dnsproxyd", len(msg))
	}

	var d net.Dialer
	c, err := d.DialContext(ctx, "unix", androidDNSSocketPath)
	if err != nil {
		return nil, fmt.Errorf("androiddns: dnsproxyd: %w", err)
	}
	defer c.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = c.SetDeadline(dl)
	}
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stop()

	if _, err := c.Write([]byte(cmd + "\x00")); err != nil {
		return nil, fmt.Errorf("androiddns: enviando query: %w", err)
	}
	if uc, ok := c.(*net.UnixConn); ok {
		_ = uc.CloseWrite()
	}

	var head [4]byte
	if _, err := io.ReadFull(c, head[:]); err != nil {
		return nil, fmt.Errorf("androiddns: lendo resposta: %w", err)
	}
	if head[0] >= '0' && head[0] <= '9' {
		rest, _ := io.ReadAll(io.LimitReader(c, 256))
		text := strings.TrimRight(string(head[:])+string(rest), "\x00")
		return nil, fmt.Errorf("androiddns: dnsproxyd: %s", text)
	}
	if res := int32(binary.BigEndian.Uint32(head[:])); res < 0 {
		return nil, fmt.Errorf("androiddns: dnsproxyd erro %d (%v)", res, syscall.Errno(-res))
	}

	var lenbuf [4]byte
	if _, err := io.ReadFull(c, lenbuf[:]); err != nil {
		return nil, fmt.Errorf("androiddns: lendo tamanho da resposta: %w", err)
	}
	ansLen := int32(binary.BigEndian.Uint32(lenbuf[:]))
	if ansLen < 0 || ansLen > 64<<10 {
		return nil, fmt.Errorf("androiddns: tamanho de resposta inválido (%d)", ansLen)
	}
	ans := make([]byte, ansLen)
	if _, err := io.ReadFull(c, ans); err != nil {
		return nil, fmt.Errorf("androiddns: lendo resposta DNS: %w", err)
	}
	return ans, nil
}
