package udp

import (
	"errors"
	"net"
	"os"
	"testing"
	"time"
)

func TestDTLSPacketConnReadDeadlineCanInterruptAndReset(t *testing.T) {
	peer := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 3389}
	c := &dtlsPacketConn{
		Connection: &Connection{recvChan: make(chan []byte, 2), closeChan: make(chan struct{})},
		peer:       peer, changed: make(chan struct{}),
	}
	defer close(c.closeChan)
	read := make(chan error, 1)
	go func() { _, _, err := c.ReadFrom(make([]byte, 16)); read <- err }()
	if err := c.SetReadDeadline(time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-read:
		if !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("read error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("read deadline did not interrupt the read")
	}
	if err := c.SetReadDeadline(time.Time{}); err != nil {
		t.Fatal(err)
	}
	c.recvChan <- []byte("first")
	c.recvChan <- []byte("second")
	dst := make([]byte, 16)
	for _, want := range []string{"first", "second"} {
		n, from, err := c.ReadFrom(dst)
		if err != nil || from != peer || string(dst[:n]) != want {
			t.Fatalf("read = %q from %v, %v; want %q from %v", dst[:n], from, err, want, peer)
		}
	}
	if _, err := c.WriteTo([]byte("wrong destination"), &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1}); !errors.Is(err, net.ErrWriteToConnected) {
		t.Fatalf("write to another peer: %v", err)
	}
}

func BenchmarkDTLSPacketConnPeerCheck(b *testing.B) {
	c := &dtlsPacketConn{peer: &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 3389}}
	other := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 2), Port: 3389}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := c.WriteTo(nil, other); !errors.Is(err, net.ErrWriteToConnected) {
			b.Fatalf("write to another peer: %v", err)
		}
	}
}
