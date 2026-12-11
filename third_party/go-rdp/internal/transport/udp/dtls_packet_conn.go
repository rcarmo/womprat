package udp

import (
	"net"
	"os"
	"sync"
	"time"
)

// dtlsPacketConn presents the already connected RDP-UDP tunnel as a datagram
// transport. Read deadlines must wake an in-progress read: Pion uses them to
// interrupt the underlying socket when the handshake context is cancelled.
type dtlsPacketConn struct {
	*Connection
	peer         *net.UDPAddr
	mu           sync.Mutex
	readDeadline time.Time
	changed      chan struct{}
}

func (c *dtlsPacketConn) ReadFrom(dst []byte) (int, net.Addr, error) {
	for {
		c.mu.Lock()
		deadline, changed := c.readDeadline, c.changed
		c.mu.Unlock()
		var expiry <-chan time.Time
		var timer *time.Timer
		if !deadline.IsZero() {
			left := time.Until(deadline)
			if left <= 0 {
				return 0, nil, os.ErrDeadlineExceeded
			}
			timer = time.NewTimer(left)
			expiry = timer.C
		}
		select {
		case <-c.closeChan:
			if timer != nil {
				timer.Stop()
			}
			return 0, nil, net.ErrClosed
		case <-changed:
			if timer != nil {
				timer.Stop()
			}
			continue
		case <-expiry:
			return 0, nil, os.ErrDeadlineExceeded
		case packet := <-c.recvChan:
			if timer != nil {
				timer.Stop()
			}
			return copy(dst, packet), c.peer, nil
		}
	}
}

func (c *dtlsPacketConn) WriteTo(p []byte, peer net.Addr) (int, error) {
	target, ok := peer.(*net.UDPAddr)
	if !ok || target == nil || target.Port != c.peer.Port || target.Zone != c.peer.Zone || !target.IP.Equal(c.peer.IP) {
		return 0, net.ErrWriteToConnected
	}
	return c.Write(p)
}

func (c *dtlsPacketConn) SetDeadline(t time.Time) error {
	_ = c.SetReadDeadline(t)
	return c.SetWriteDeadline(t)
}

func (c *dtlsPacketConn) SetReadDeadline(t time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.readDeadline = t
	close(c.changed)
	c.changed = make(chan struct{})
	return nil
}

func (c *dtlsPacketConn) SetWriteDeadline(t time.Time) error {
	return c.conn.SetWriteDeadline(t)
}
