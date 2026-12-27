package main

import (
	"bytes"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestTcpPrintSingleConnectionPerJob(t *testing.T) {
	resetTCPPrintPoolForTest()
	t.Cleanup(resetTCPPrintPoolForTest)

	var dials atomic.Int32
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	addr := ln.Addr().String()

	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			dials.Add(1)
			_, _ = io.Copy(io.Discard, c)
			// Keep accepted sockets open — pool reuses them (no per-job close).
		}
	}()

	if err := preparePrint(printerTarget{Scheme: schemeTCP, TCPHostPort: addr, Display: addr}); err != nil {
		t.Fatalf("preparePrint tcp: %v", err)
	}
	payload := []byte{0x1B, 0x40, 'O', 'K', '\n'}
	target := printerTarget{Scheme: schemeTCP, TCPHostPort: addr, Display: addr}
	if err := printToTarget(target, payload); err != nil {
		t.Fatalf("printToTarget: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for dials.Load() < 1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := dials.Load(); got != 1 {
		t.Fatalf("first tcp print dial count %d want 1", got)
	}
}

func TestTcpPrintReusesConnection(t *testing.T) {
	resetTCPPrintPoolForTest()
	t.Cleanup(resetTCPPrintPoolForTest)

	var dials atomic.Int32
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	addr := ln.Addr().String()

	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			dials.Add(1)
			_, _ = io.Copy(io.Discard, c)
		}
	}()

	target := printerTarget{Scheme: schemeTCP, TCPHostPort: addr, Display: addr}
	payload := []byte{0x1B, 0x40, 'A', '\n'}
	for i := 0; i < 3; i++ {
		if err := printToTarget(target, payload); err != nil {
			t.Fatalf("print %d: %v", i, err)
		}
	}

	deadline := time.Now().Add(2 * time.Second)
	for dials.Load() < 1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := dials.Load(); got != 1 {
		t.Fatalf("three prints to same target: dial count %d want 1 (reuse)", got)
	}
}

// fakePrinter accepts connections, records every byte and counts connections.
type fakePrinter struct {
	ln    net.Listener
	addr  string
	dials atomic.Int32
	mu    sync.Mutex
	got   bytes.Buffer
	conns []net.Conn
}

func startFakePrinter(t *testing.T, addr string) *fakePrinter {
	t.Helper()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	p := &fakePrinter{ln: ln, addr: ln.Addr().String()}
	t.Cleanup(p.powerOff)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			p.mu.Lock()
			p.conns = append(p.conns, c)
			p.mu.Unlock()
			p.dials.Add(1)
			go func() {
				buf := make([]byte, 1024)
				for {
					n, err := c.Read(buf)
					p.mu.Lock()
					p.got.Write(buf[:n])
					p.mu.Unlock()
					if err != nil {
						return
					}
				}
			}()
		}
	}()
	return p
}

func (p *fakePrinter) received() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.got.String()
}

func (p *fakePrinter) dropConnections() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, c := range p.conns {
		_ = c.Close()
	}
	p.conns = nil
}

func (p *fakePrinter) powerOff() {
	_ = p.ln.Close()
	p.dropConnections()
}

func waitUntil(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout: %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestTcpPrintFailsWhenPrinterIsGone(t *testing.T) {
	resetTCPPrintPoolForTest()
	t.Cleanup(resetTCPPrintPoolForTest)
	p := startFakePrinter(t, "127.0.0.1:0")
	if err := tcpPrint(p.addr, []byte("ticket1")); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "ticket1 received", func() bool { return p.received() == "ticket1" })

	p.powerOff()
	time.Sleep(100 * time.Millisecond)
	if err := tcpPrint(p.addr, []byte("ticket2")); !errors.Is(err, errPrinterNotReady) {
		t.Fatalf("printer is off, err=%v want errPrinterNotReady", err)
	}

	// Back on at the same address: the next ticket reconnects by itself.
	p2 := startFakePrinter(t, p.addr)
	if err := tcpPrint(p.addr, []byte("ticket3")); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "ticket3 received", func() bool { return p2.received() == "ticket3" })
}

func TestTcpPrintReconnectsAfterPrinterDropsConnection(t *testing.T) {
	resetTCPPrintPoolForTest()
	t.Cleanup(resetTCPPrintPoolForTest)
	p := startFakePrinter(t, "127.0.0.1:0")
	if err := tcpPrint(p.addr, []byte("A")); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "A received", func() bool { return p.received() == "A" })
	p.dropConnections()
	time.Sleep(100 * time.Millisecond)
	if err := tcpPrint(p.addr, []byte("B")); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "B received once", func() bool { return p.received() == "AB" })
	if got := p.dials.Load(); got != 2 {
		t.Fatalf("dials=%d want 2", got)
	}
}

func TestTcpPrintKeepsConnectionWhenPrinterSendsStatus(t *testing.T) {
	resetTCPPrintPoolForTest()
	t.Cleanup(resetTCPPrintPoolForTest)
	p := startFakePrinter(t, "127.0.0.1:0")
	for _, s := range []string{"A", "B", "C"} {
		if err := tcpPrint(p.addr, []byte(s)); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, "accepted", func() bool { return p.dials.Load() == 1 })
		p.mu.Lock()
		_, _ = p.conns[0].Write([]byte{0x12, 0x14})
		p.mu.Unlock()
		time.Sleep(20 * time.Millisecond)
	}
	waitUntil(t, "ABC received", func() bool { return p.received() == "ABC" })
	if got := p.dials.Load(); got != 1 {
		t.Fatalf("dials=%d want 1", got)
	}
}

// A printer waiting for paper stops reading; the ticket must arrive whole once it goes on.
func TestTcpPrintSurvivesPausedPrinter(t *testing.T) {
	resetTCPPrintPoolForTest()
	t.Cleanup(resetTCPPrintPoolForTest)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	const size = 4 << 20 // larger than the socket buffers, so the writer really has to wait
	got := make(chan int64, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		time.Sleep(time.Second)
		n, _ := io.CopyN(io.Discard, c, size)
		got <- n
	}()
	if err := tcpPrint(ln.Addr().String(), make([]byte, size)); err != nil {
		t.Fatal(err)
	}
	if n := <-got; n != size {
		t.Fatalf("received %d of %d bytes", n, size)
	}
}

// brokenConn accepts n bytes, then fails; reads block until Close.
type brokenConn struct {
	net.Conn
	n int
}

func (c brokenConn) Write([]byte) (int, error)        { return c.n, errors.New("broken") }
func (c brokenConn) SetWriteDeadline(time.Time) error { return nil }

func TestTcpPrintResendsOnlyWhenNothingWasSent(t *testing.T) {
	for _, tc := range []struct {
		name     string
		sent     int
		wantErr  bool
		wantText string
	}{
		{"nothing sent: reconnect and print once", 0, false, "ticket"},
		{"partly sent: fail, never print twice", 3, true, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resetTCPPrintPoolForTest()
			t.Cleanup(resetTCPPrintPoolForTest)
			p := startFakePrinter(t, "127.0.0.1:0")
			a, b := net.Pipe()
			t.Cleanup(func() { _ = b.Close() })
			lanPrintPool.keep(p.addr, brokenConn{Conn: a, n: tc.sent})

			err := tcpPrint(p.addr, []byte("ticket"))
			if (err != nil) != tc.wantErr {
				t.Fatalf("err=%v wantErr=%v", err, tc.wantErr)
			}
			time.Sleep(50 * time.Millisecond)
			if got := p.received(); got != tc.wantText {
				t.Fatalf("printer received %q want %q", got, tc.wantText)
			}
		})
	}
}
