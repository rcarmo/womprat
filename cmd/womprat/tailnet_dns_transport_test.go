package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"tailscale.com/types/dnstype"
)

func TestSmithDNSOverTailnetTCPAndNoHostFallback(t *testing.T) {
	const resolverIP = "100.70.0.53"
	const answerIP = "100.101.102.103"
	var routeCalls, dialCalls []string
	route := func(ip netip.Addr) (string, error) {
		routeCalls = append(routeCalls, ip.String())
		if ip.String() != resolverIP {
			return "", errors.New("not a Tailscale route")
		}
		return resolverIP + " via relay (0.0.0.0/0)", nil
	}
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		dialCalls = append(dialCalls, network+"/"+address)
		server, client := net.Pipe()
		go func() {
			defer server.Close()
			var size uint16
			if binary.Read(server, binary.BigEndian, &size) != nil {
				return
			}
			question := make([]byte, size)
			if _, err := io.ReadFull(server, question); err != nil {
				return
			}
			var parsed dnsmessage.Message
			if parsed.Unpack(question) != nil || len(parsed.Questions) != 1 || parsed.Questions[0].Name.String() != "smith.local." {
				return
			}
			packet := dnsAnswer(t, "smith.local", "A", netip.MustParseAddr(answerIP))
			binary.BigEndian.PutUint16(packet[:2], parsed.Header.ID)
			_ = binary.Write(server, binary.BigEndian, uint16(len(packet)))
			_, _ = server.Write(packet)
		}()
		return client, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	packet, server, transport, peerRoute, err := queryDNSOverTailnet(ctx, "smith.local", "A", []*dnstype.Resolver{{Addr: resolverIP}}, route, dial)
	if err != nil {
		t.Fatal(err)
	}
	ips, err := tailnetDNSAddresses(packet, "A")
	if err != nil || len(ips) != 1 || ips[0].String() != answerIP {
		t.Fatalf("DNS response = %v, %v", ips, err)
	}
	if server != resolverIP || transport != "tsnet TCP DNS" || !strings.Contains(peerRoute, "relay") || len(routeCalls) != 1 || routeCalls[0] != resolverIP || len(dialCalls) != 1 || dialCalls[0] != "tcp/"+resolverIP+":53" {
		t.Fatalf("transport: server=%q type=%q route=%q routes=%v dials=%v", server, transport, peerRoute, routeCalls, dialCalls)
	}
	dialCalls = nil
	_, _, _, _, err = queryDNSOverTailnet(ctx, "smith.local", "A", []*dnstype.Resolver{{Addr: "192.168.1.53"}}, func(netip.Addr) (string, error) { return "", errors.New("no tailnet route") }, dial)
	if err == nil || len(dialCalls) != 0 {
		t.Fatalf("host/LAN fallback attempted: %v, %v", dialCalls, err)
	}
}

func TestTailnetDNSQuestionNameComparisonIsCaseInsensitive(t *testing.T) {
	const answerIP = "100.101.102.103"
	for _, tt := range []struct {
		name         string
		responseName string
		wantErr      bool
	}{
		{name: "lowercase echo", responseName: "mixed.case.tailnet.ts.net"},
		{name: "different name", responseName: "other.case.tailnet.ts.net", wantErr: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			response := dnsAnswer(t, tt.responseName, "A", netip.MustParseAddr(answerIP))
			dial := func(context.Context, string, string) (net.Conn, error) {
				server, client := net.Pipe()
				go func() {
					defer server.Close()
					var size uint16
					if binary.Read(server, binary.BigEndian, &size) != nil {
						return
					}
					question := make([]byte, size)
					if _, err := io.ReadFull(server, question); err != nil {
						return
					}
					packet := append([]byte(nil), response...)
					copy(packet[:2], question[:2])
					_ = binary.Write(server, binary.BigEndian, uint16(len(packet)))
					_, _ = server.Write(packet)
				}()
				return client, nil
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			packet, _, _, _, err := queryDNSOverTailnet(ctx, "Mixed.Case.Tailnet.TS.Net", "A", []*dnstype.Resolver{{Addr: "100.70.0.53"}}, func(netip.Addr) (string, error) {
				return "tailnet peer", nil
			}, dial)
			if tt.wantErr {
				if err == nil || !strings.Contains(err.Error(), "does not match query") {
					t.Fatalf("different question name was not rejected: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			ips, err := tailnetDNSAddresses(packet, "A")
			if err != nil || len(ips) != 1 || ips[0].String() != answerIP {
				t.Fatalf("DNS response = %v, %v", ips, err)
			}
		})
	}
}

func TestTailnetDNSRejectsEmptyTCPResponse(t *testing.T) {
	dial := func(context.Context, string, string) (net.Conn, error) {
		server, client := net.Pipe()
		go func() {
			defer server.Close()
			var size uint16
			if binary.Read(server, binary.BigEndian, &size) != nil {
				return
			}
			question := make([]byte, size)
			if _, err := io.ReadFull(server, question); err != nil {
				return
			}
			_ = binary.Write(server, binary.BigEndian, uint16(0))
		}()
		return client, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, _, _, _, err := queryDNSOverTailnet(ctx, "empty.example", "A", []*dnstype.Resolver{{Addr: "100.70.0.53"}}, func(netip.Addr) (string, error) {
		return "tailnet peer", nil
	}, dial)
	if err == nil || err.Error() != "TCP DNS response is empty" {
		t.Fatalf("empty TCP DNS response error = %v", err)
	}
}

func TestSmithDNSOverTailnetExitNodeDoH(t *testing.T) {
	const ip = "100.70.0.2"
	var dialCalls []string
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		dialCalls = append(dialCalls, network+"/"+address)
		server, client := net.Pipe()
		go func() {
			defer server.Close()
			request, err := http.ReadRequest(bufio.NewReader(server))
			if err != nil {
				return
			}
			defer request.Body.Close()
			question, err := io.ReadAll(request.Body)
			if err != nil || request.URL.Path != "/dns-query" || request.Header.Get("Content-Type") != "application/dns-message" {
				return
			}
			var parsed dnsmessage.Message
			if parsed.Unpack(question) != nil {
				return
			}
			packet := dnsAnswer(t, "smith.local", "A", netip.MustParseAddr("100.101.102.103"))
			binary.BigEndian.PutUint16(packet[:2], parsed.Header.ID)
			_, _ = server.Write([]byte("HTTP/1.1 200 OK\r\nContent-Type: application/dns-message\r\nContent-Length: " + strconv.Itoa(len(packet)) + "\r\n\r\n"))
			_, _ = server.Write(packet)
		}()
		return client, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	packet, server, transport, route, err := queryDNSOverTailnet(ctx, "smith.local", "A", []*dnstype.Resolver{{Addr: "http://" + ip + ":8080/dns-query"}}, func(ip netip.Addr) (string, error) {
		return ip.String() + " via relay", nil
	}, dial)
	if err != nil {
		t.Fatal(err)
	}
	ips, err := tailnetDNSAddresses(packet, "A")
	if err != nil || len(ips) != 1 || ips[0].String() != "100.101.102.103" || server != "http://"+ip+":8080/dns-query" || transport != "tsnet TCP exit-node DoH" || !strings.Contains(route, "relay") || len(dialCalls) != 1 || dialCalls[0] != "tcp/"+ip+":8080" {
		t.Fatalf("DoH: ips=%v err=%v server=%q transport=%q route=%q dials=%v", ips, err, server, transport, route, dialCalls)
	}
}

func TestTailnetDNSUsesCryptoRandomQueryIDsAndRejectsMismatch(t *testing.T) {
	ids := make(chan uint16, 8)
	corrupt := false
	dial := func(context.Context, string, string) (net.Conn, error) {
		responseCorrupt := corrupt
		server, client := net.Pipe()
		go func() {
			defer server.Close()
			var size uint16
			if binary.Read(server, binary.BigEndian, &size) != nil {
				return
			}
			question := make([]byte, size)
			if _, err := io.ReadFull(server, question); err != nil {
				return
			}
			id := binary.BigEndian.Uint16(question[:2])
			ids <- id
			packet := dnsAnswer(t, "random.example", "A", netip.MustParseAddr("100.80.0.7"))
			binary.BigEndian.PutUint16(packet[:2], id)
			if responseCorrupt {
				packet[1] ^= 0x01
			}
			_ = binary.Write(server, binary.BigEndian, uint16(len(packet)))
			_, _ = server.Write(packet)
		}()
		return client, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	resolver := []*dnstype.Resolver{{Addr: "100.70.0.53"}}
	route := func(netip.Addr) (string, error) { return "tailnet peer", nil }
	seen := make(map[uint16]bool)
	for range 4 {
		if _, _, _, _, err := queryDNSOverTailnet(ctx, "random.example", "A", resolver, route, dial); err != nil {
			t.Fatal(err)
		}
		seen[<-ids] = true
	}
	if len(seen) < 2 {
		t.Fatalf("consecutive query IDs did not vary: %v", seen)
	}
	corrupt = true
	if _, _, _, _, err := queryDNSOverTailnet(ctx, "random.example", "A", resolver, route, dial); err == nil || !strings.Contains(err.Error(), "does not match query") {
		t.Fatalf("mismatched response ID was not rejected: %v", err)
	}
}

func TestTailnetDNSAcceptsNearMaximumDoHResponse(t *testing.T) {
	name, err := dnsmessage.NewName("large.example.")
	if err != nil {
		t.Fatal(err)
	}
	texts := make([]string, 255)
	for i := range texts {
		texts[i] = strings.Repeat("x", 255)
	}
	msg := dnsmessage.Message{
		Header:    dnsmessage.Header{Response: true},
		Questions: []dnsmessage.Question{{Name: name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}},
		Answers: []dnsmessage.Resource{{
			Header: dnsmessage.ResourceHeader{Name: name, Class: dnsmessage.ClassINET, TTL: 60},
			Body:   &dnsmessage.TXTResource{TXT: texts},
		}},
	}
	body, err := msg.Pack()
	if err != nil {
		t.Fatal(err)
	}
	if len(body) <= 60000 || len(body) > maxDNSPacketBytes {
		t.Fatalf("large valid DNS response length = %d, want (60000, %d]", len(body), maxDNSPacketBytes)
	}
	dial := func(context.Context, string, string) (net.Conn, error) {
		server, client := net.Pipe()
		go func() {
			defer server.Close()
			request, err := http.ReadRequest(bufio.NewReader(server))
			if err != nil {
				return
			}
			defer request.Body.Close()
			question, err := io.ReadAll(request.Body)
			if err != nil {
				return
			}
			packet := append([]byte(nil), body...)
			copy(packet[:2], question[:2])
			_, _ = server.Write([]byte("HTTP/1.1 200 OK\r\nContent-Type: application/dns-message\r\nContent-Length: " + strconv.Itoa(len(packet)) + "\r\n\r\n"))
			_, _ = server.Write(packet)
		}()
		return client, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	packet, _, _, _, err := queryDNSOverTailnet(ctx, "large.example", "A", []*dnstype.Resolver{{Addr: "http://100.70.0.2:8080/dns-query"}}, func(netip.Addr) (string, error) {
		return "tailnet peer", nil
	}, dial)
	if err != nil {
		t.Fatal(err)
	}
	if len(packet) != len(body) {
		t.Fatalf("returned DNS packet length = %d, want %d", len(packet), len(body))
	}
}

func TestTailnetDNSRejectsOversizeDoHResponse(t *testing.T) {
	const ip = "100.70.0.2"
	dial := func(context.Context, string, string) (net.Conn, error) {
		server, client := net.Pipe()
		go func() {
			defer server.Close()
			request, err := http.ReadRequest(bufio.NewReader(server))
			if err != nil {
				return
			}
			_, _ = io.Copy(io.Discard, request.Body)
			_ = request.Body.Close()
			body := make([]byte, maxDNSPacketBytes+1)
			_, _ = server.Write([]byte("HTTP/1.1 200 OK\r\nContent-Type: application/dns-message\r\nContent-Length: " + strconv.Itoa(len(body)) + "\r\n\r\n"))
			_, _ = server.Write(body)
		}()
		return client, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, _, _, _, err := queryDNSOverTailnet(ctx, "large.example", "A", []*dnstype.Resolver{{Addr: "http://" + ip + ":8080/dns-query"}}, func(netip.Addr) (string, error) { return "tailnet peer", nil }, dial)
	if err == nil || !strings.Contains(err.Error(), "exceeds maximum DNS message size") {
		t.Fatalf("oversize DoH response was not rejected clearly: %v", err)
	}
}

func TestTailnetDNSRejectsEmptyDoHResponse(t *testing.T) {
	dial := func(context.Context, string, string) (net.Conn, error) {
		server, client := net.Pipe()
		go func() {
			defer server.Close()
			request, err := http.ReadRequest(bufio.NewReader(server))
			if err != nil {
				return
			}
			_, _ = io.Copy(io.Discard, request.Body)
			_ = request.Body.Close()
			_, _ = server.Write([]byte("HTTP/1.1 200 OK\r\nContent-Type: application/dns-message\r\nContent-Length: 0\r\n\r\n"))
		}()
		return client, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, _, _, _, err := queryDNSOverTailnet(ctx, "empty.example", "A", []*dnstype.Resolver{{Addr: "http://100.70.0.2:8080/dns-query"}}, func(netip.Addr) (string, error) {
		return "tailnet peer", nil
	}, dial)
	if err == nil || err.Error() != "DoH response is empty" {
		t.Fatalf("empty DoH response error = %v", err)
	}
}

func TestTailnetDNSCancelsWhileReadingDoHResponse(t *testing.T) {
	bodyStarted := make(chan struct{})
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		server, client := net.Pipe()
		go func() {
			defer server.Close()
			request, err := http.ReadRequest(bufio.NewReader(server))
			if err != nil {
				return
			}
			_, _ = io.Copy(io.Discard, request.Body)
			_ = request.Body.Close()
			_, _ = server.Write([]byte("HTTP/1.1 200 OK\r\nContent-Type: application/dns-message\r\nContent-Length: 100\r\n\r\n"))
			close(bodyStarted)
			<-ctx.Done()
		}()
		return client, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		_, _, _, _, err := queryDNSOverTailnet(ctx, "cancel.example", "A", []*dnstype.Resolver{{Addr: "http://100.70.0.2:8080/dns-query"}}, func(netip.Addr) (string, error) {
			return "tailnet peer", nil
		}, dial)
		result <- err
	}()
	select {
	case <-bodyStarted:
		cancel()
	case <-time.After(2 * time.Second):
		cancel()
		t.Fatal("timed out waiting for DoH response body")
	}
	select {
	case err := <-result:
		if err == nil || !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled DoH body read error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for canceled DoH query")
	}
}

func TestTailnetDNSAcceptsZeroQueryID(t *testing.T) {
	oldRandRead := dnsRandRead
	dnsRandRead = func(p []byte) (int, error) {
		clear(p)
		return len(p), nil
	}
	t.Cleanup(func() { dnsRandRead = oldRandRead })

	dial := func(context.Context, string, string) (net.Conn, error) {
		server, client := net.Pipe()
		go func() {
			defer server.Close()
			var size uint16
			if binary.Read(server, binary.BigEndian, &size) != nil {
				return
			}
			question := make([]byte, size)
			if _, err := io.ReadFull(server, question); err != nil || binary.BigEndian.Uint16(question[:2]) != 0 {
				return
			}
			packet := dnsAnswer(t, "zero.example", "A", netip.MustParseAddr("100.70.0.8"))
			_ = binary.Write(server, binary.BigEndian, uint16(len(packet)))
			_, _ = server.Write(packet)
		}()
		return client, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	packet, _, _, _, err := queryDNSOverTailnet(ctx, "zero.example", "A", []*dnstype.Resolver{{Addr: "100.70.0.53"}}, func(netip.Addr) (string, error) {
		return "tailnet peer", nil
	}, dial)
	if err != nil {
		t.Fatal(err)
	}
	ips, err := tailnetDNSAddresses(packet, "A")
	if err != nil || len(ips) != 1 || ips[0].String() != "100.70.0.8" {
		t.Fatalf("zero-ID DNS response = %v, %v", ips, err)
	}
}

func TestTailnetOnlyDNSRejectsUnsupportedAndUnroutedResolvers(t *testing.T) {
	called := false
	dial := func(context.Context, string, string) (net.Conn, error) {
		called = true
		return nil, errors.New("should not dial")
	}
	route := func(netip.Addr) (string, error) { called = true; return "", errors.New("no route") }
	for _, resolver := range []string{"http://resolver.example/dns-query", "https://1.1.1.1/dns-query", "bad-resolver"} {
		_, _, _, _, err := queryDNSOverTailnet(context.Background(), "smith.local", "A", []*dnstype.Resolver{{Addr: resolver}}, route, dial)
		if err == nil || called {
			t.Fatalf("resolver %q bypassed fail-closed rule: err=%v called=%t", resolver, err, called)
		}
	}
}
