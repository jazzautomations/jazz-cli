//go:build linux

package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAndroidDNSQueryResNSend(t *testing.T) {
	ln, err := net.Listen("unix", filepath.Join(t.TempDir(), "dnsproxyd"))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	old := androidDNSSocketPath
	androidDNSSocketPath = ln.Addr().String()
	defer func() { androidDNSSocketPath = old }()

	query := []byte{0x12, 0x34, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0}
	serveErr := make(chan error, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			serveErr <- err
			return
		}
		defer c.Close()
		buf := make([]byte, 1024)
		n, err := c.Read(buf)
		if err != nil {
			serveErr <- err
			return
		}
		cmd := string(buf[:n])
		if !strings.HasPrefix(cmd, "resnsend 0 0 ") || !strings.HasSuffix(cmd, "\x00") {
			serveErr <- os.ErrInvalid
			return
		}
		enc := strings.TrimSuffix(strings.TrimPrefix(cmd, "resnsend 0 0 "), "\x00")
		got, err := base64.StdEncoding.DecodeString(enc)
		if err != nil || !bytes.Equal(got, query) {
			serveErr <- os.ErrInvalid
			return
		}
		var out bytes.Buffer
		_ = binary.Write(&out, binary.BigEndian, int32(0))
		_ = binary.Write(&out, binary.BigEndian, int32(len(got)))
		out.Write(got)
		if _, err := c.Write(out.Bytes()); err != nil {
			serveErr <- err
			return
		}
		serveErr <- nil
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ans, err := androidDNSQueryResNSend(ctx, query)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if !bytes.Equal(ans, query) {
		t.Fatalf("resposta %x, queria %x", ans, query)
	}
	if err := <-serveErr; err != nil {
		t.Fatalf("fake dnsproxyd: %v", err)
	}
}

func TestAndroidDNSQueryTextError(t *testing.T) {
	ln, err := net.Listen("unix", filepath.Join(t.TempDir(), "dnsproxyd"))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	old := androidDNSSocketPath
	androidDNSSocketPath = ln.Addr().String()
	defer func() { androidDNSSocketPath = old }()

	go func() {
		c, err := ln.Accept()
		if err == nil {
			_, _ = c.Write([]byte("500 Command not recognized\x00"))
			_ = c.Close()
		}
	}()

	_, err = androidDNSQueryResNSend(context.Background(), []byte{1, 2, 3})
	if err == nil || !strings.Contains(err.Error(), "500 Command not recognized") {
		t.Fatalf("erro %v, queria texto 500 do daemon", err)
	}
}

func TestAndroidDNSResolverEndToEnd(t *testing.T) {
	ln, err := net.Listen("unix", filepath.Join(t.TempDir(), "dnsproxyd"))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	old := androidDNSSocketPath
	androidDNSSocketPath = ln.Addr().String()
	defer func() { androidDNSSocketPath = old }()

	serveErr := make(chan error, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			serveErr <- err
			return
		}
		defer c.Close()
		buf := make([]byte, 1024)
		n, err := c.Read(buf)
		if err != nil {
			serveErr <- err
			return
		}
		cmd := string(buf[:n])
		if !strings.HasPrefix(cmd, "resnsend 0 0 ") || !strings.HasSuffix(cmd, "\x00") {
			serveErr <- os.ErrInvalid
			return
		}
		enc := strings.TrimSuffix(strings.TrimPrefix(cmd, "resnsend 0 0 "), "\x00")
		q, err := base64.StdEncoding.DecodeString(enc)
		if err != nil || len(q) < 12 {
			serveErr <- os.ErrInvalid
			return
		}
		// A minimal valid answer: copy only the header/question (Go may append
		// an EDNS OPT record to the query), set QR+RA, add one compressed A
		// record for 192.0.2.1. The fake daemon only needs enough wire format
		// for Go's resolver to prove the whole path end to end.
		qend := 12
		for {
			if qend >= len(q) {
				serveErr <- os.ErrInvalid
				return
			}
			l := int(q[qend])
			qend++
			if l == 0 {
				break
			}
			if l&0xc0 != 0 || qend+l > len(q) {
				serveErr <- os.ErrInvalid
				return
			}
			qend += l
		}
		qend += 4 // qtype+qclass
		if qend > len(q) {
			serveErr <- os.ErrInvalid
			return
		}
		ans := append([]byte(nil), q[:qend]...)
		binary.BigEndian.PutUint16(ans[2:4], 0x8180)
		binary.BigEndian.PutUint16(ans[6:8], 1) // ANCOUNT
		binary.BigEndian.PutUint16(ans[8:10], 0)
		binary.BigEndian.PutUint16(ans[10:12], 0)
		ans = append(ans, 0xc0, 0x0c, 0, 1, 0, 1, 0, 0, 0, 0, 0, 4, 192, 0, 2, 1)
		var out bytes.Buffer
		_ = binary.Write(&out, binary.BigEndian, int32(0))
		_ = binary.Write(&out, binary.BigEndian, int32(len(ans)))
		out.Write(ans)
		if _, err := c.Write(out.Bytes()); err != nil {
			serveErr <- err
			return
		}
		serveErr <- nil
	}()

	r := &net.Resolver{PreferGo: true, Dial: androidDNSDial}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	addrs, err := r.LookupNetIP(ctx, "ip4", "example.com.")
	if err != nil {
		t.Fatalf("LookupNetIP: %v", err)
	}
	if len(addrs) != 1 || addrs[0].String() != "192.0.2.1" {
		t.Fatalf("addrs %v, queria [192.0.2.1]", addrs)
	}
	if err := <-serveErr; err != nil {
		t.Fatalf("fake dnsproxyd: %v", err)
	}
}

func TestAndroidDNSConnFraming(t *testing.T) {
	old := androidDNSQuery
	androidDNSQuery = func(ctx context.Context, msg []byte) ([]byte, error) {
		return append([]byte("ok:"), msg...), nil
	}
	defer func() { androidDNSQuery = old }()

	c := &androidDNSConn{}
	query := []byte{9, 8, 7}
	frame := append([]byte{0, byte(len(query))}, query...)
	if n, err := c.Write(frame[:1]); n != 1 || err != nil {
		t.Fatalf("write parcial 1: n=%d err=%v", n, err)
	}
	if n, err := c.Write(frame[1:]); n != len(frame)-1 || err != nil {
		t.Fatalf("write parcial 2: n=%d err=%v", n, err)
	}
	wantPayload := append([]byte("ok:"), query...)
	want := make([]byte, 2+len(wantPayload))
	binary.BigEndian.PutUint16(want[:2], uint16(len(wantPayload)))
	copy(want[2:], wantPayload)
	got := make([]byte, len(want))
	n, err := c.Read(got)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if n != len(want) || !bytes.Equal(got[:n], want) {
		t.Fatalf("frame %x n=%d, queria %x", got[:n], n, want)
	}
}
