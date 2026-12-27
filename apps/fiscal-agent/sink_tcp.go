package main

import (
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"
)

// lanPrinterDialer bounds how long a silent loss (cable pulled, power cut) goes unnoticed on an
// idle connection: about 5s + 3×2s. Keep-alive pauses while sent data is unacknowledged; that case
// is left to the OS retransmission limit. Do NOT add TCP_USER_TIMEOUT / TCP_MAXRT to shorten it:
// on Linux it also cuts off a printer that is only waiting for paper and loses the rest of the ticket.
var lanPrinterDialer = net.Dialer{
	Timeout: 8 * time.Second,
	KeepAliveConfig: net.KeepAliveConfig{
		Enable:   true,
		Idle:     5 * time.Second,
		Interval: 2 * time.Second,
		Count:    3,
	},
}

// tcpPrintPool keeps one open LAN socket per host:port so firmware does not re-print
// +EVENT=SOCKA_* on every job connect/disconnect.
type tcpPrintPool struct {
	mu    sync.Mutex
	conns map[string]*lanPrinterConn
}

var lanPrintPool tcpPrintPool

// lanPrinterConn is a pooled socket with a reader that always listens. The first write to a
// socket the printer already closed still succeeds, so only a read can tell that it is gone.
type lanPrinterConn struct {
	net.Conn
	gone chan struct{} // closed once the connection is unusable
}

func newLANPrinterConn(c net.Conn) *lanPrinterConn {
	pc := &lanPrinterConn{Conn: c, gone: make(chan struct{})}
	go func() {
		_, _ = io.Copy(io.Discard, c) // status bytes are ignored; returns on EOF or error
		_ = c.Close()
		close(pc.gone)
	}()
	return pc
}

func (pc *lanPrinterConn) usable() bool {
	select {
	case <-pc.gone:
		return false
	default:
		return true
	}
}

// keep is the ONLY place a connection enters the pool.
func (p *tcpPrintPool) keep(hostPort string, c net.Conn) *lanPrinterConn {
	if p.conns == nil {
		p.conns = make(map[string]*lanPrinterConn)
	}
	pc := newLANPrinterConn(c)
	p.conns[hostPort] = pc
	return pc
}

func (p *tcpPrintPool) drop(hostPort string) {
	if pc := p.conns[hostPort]; pc != nil {
		_ = pc.Close()
		delete(p.conns, hostPort)
	}
}

func (p *tcpPrintPool) print(hostPort string, data []byte) error {
	hostPort = strings.TrimSpace(hostPort)
	if hostPort == "" {
		return fmt.Errorf("%w: empty tcp host:port", errPrinterNotReady)
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if pc := p.conns[hostPort]; pc != nil && pc.usable() {
		sent, err := tcpWrite(pc, data)
		if err == nil {
			return nil
		}
		if sent > 0 {
			// Part of the ticket may be on paper: resending could print it twice.
			p.drop(hostPort)
			return err
		}
	}
	p.drop(hostPort)

	c, err := lanPrinterDialer.Dial("tcp", hostPort)
	if err != nil {
		return fmt.Errorf("%w: %w", errPrinterNotReady, err)
	}
	if _, err := tcpWrite(p.keep(hostPort, c), data); err != nil {
		p.drop(hostPort)
		return err
	}
	return nil
}

func tcpWrite(c net.Conn, data []byte) (sent int, err error) {
	_ = c.SetWriteDeadline(time.Now().Add(12 * time.Second))
	sent, err = c.Write(data)
	if err != nil {
		return sent, fmt.Errorf("%w: %w", errPrinterNotReady, err)
	}
	return sent, nil
}

// resetTCPPrintPoolForTest closes cached LAN connections (tests only).
func resetTCPPrintPoolForTest() {
	lanPrintPool.mu.Lock()
	defer lanPrintPool.mu.Unlock()
	for host := range lanPrintPool.conns {
		lanPrintPool.drop(host)
	}
}

func tcpPrint(hostPort string, data []byte) error {
	return lanPrintPool.print(hostPort, data)
}
