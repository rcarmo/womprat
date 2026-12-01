package main

import (
	"net/netip"
	"testing"

	"tailscale.com/tailcfg"
	"tailscale.com/types/netmap"
)

func TestLocalTailnetDNSMatchesSelfPeersAndCaseInsensitively(t *testing.T) {
	self := (&tailcfg.Node{Name: "Self.Example.ts.net.", Addresses: []netip.Prefix{netip.MustParsePrefix("100.70.0.2/32")}}).View()
	peer := (&tailcfg.Node{Name: "SmItH.Example.ts.net.", Addresses: []netip.Prefix{netip.MustParsePrefix("100.70.0.3/32"), netip.MustParsePrefix("fd7a:115c:a1e0::3/128")}}).View()
	ipv4Only := (&tailcfg.Node{Name: "Printer.Example.ts.net.", Addresses: []netip.Prefix{netip.MustParsePrefix("100.70.0.4/32")}}).View()
	nm := &netmap.NetworkMap{SelfNode: self, Peers: []tailcfg.NodeView{peer, ipv4Only}, DNS: tailcfg.DNSConfig{ExtraRecords: []tailcfg.DNSRecord{{Name: "Alias.Example.test.", Value: "100.70.0.5"}}}}
	for _, tc := range []struct {
		name, record, want string
	}{
		{"self", "A", "100.70.0.2"},
		{"SELF.EXAMPLE.TS.NET.", "A", "100.70.0.2"},
		{"sMiTh", "A", "100.70.0.3"},
		{"SMITH.example.TS.NET", "AAAA", "fd7a:115c:a1e0::3"},
		{"ALIAS.example.test", "A", "100.70.0.5"},
	} {
		packet, known, err := localTailnetDNSAnswer(nm, tc.name, tc.record)
		if err != nil || !known {
			t.Fatalf("%s/%s: known=%t err=%v", tc.name, tc.record, known, err)
		}
		ips, err := tailnetDNSAddresses(packet, tc.record)
		if err != nil || len(ips) != 1 || ips[0].String() != tc.want {
			t.Fatalf("%s/%s: ips=%v err=%v, want %s", tc.name, tc.record, ips, err, tc.want)
		}
	}
	packet, known, err := localTailnetDNSAnswer(nm, "printer", "AAAA")
	ips, parseErr := tailnetDNSAddresses(packet, "AAAA")
	if err != nil || !known || parseErr != nil || len(ips) != 0 {
		t.Fatalf("IPv4-only peer AAAA must be NODATA: known=%t err=%v parseErr=%v ips=%v", known, err, parseErr, ips)
	}
}

func TestNodeMatchesDNSNamePreservesExactLowercaseSemantics(t *testing.T) {
	ascii := (&tailcfg.Node{Name: "Smith.Tailnet.TS.Net."}).View()
	longS := (&tailcfg.Node{Name: "ſmith.Tailnet.TS.Net."}).View()
	for _, tc := range []struct {
		node        tailcfg.NodeView
		query       string
		singleLabel bool
	}{
		{node: ascii, query: "ſmith", singleLabel: true},
		{node: ascii, query: "ſmith.tailnet.ts.net"},
		{node: longS, query: "smith", singleLabel: true},
		{node: longS, query: "smith.tailnet.ts.net"},
	} {
		if nodeMatchesDNSName(tc.node, tc.query, tc.singleLabel) {
			t.Fatalf("%q unexpectedly matched %q", tc.query, tc.node.Name())
		}
	}
	if !nodeMatchesDNSName(ascii, "SMITH.TAILNET.TS.NET", false) {
		t.Fatal("ASCII case differences did not match")
	}
	allocs := testing.AllocsPerRun(1000, func() {
		if !nodeMatchesDNSName(ascii, "SMITH.TAILNET.TS.NET", false) {
			panic("ASCII case differences did not match")
		}
	})
	if allocs != 0 {
		t.Fatalf("ASCII DNS name comparison allocated %.1f objects per lookup; want 0", allocs)
	}
}

func TestNodeMatchesDNSNameRejectsEmptyNormalizedNames(t *testing.T) {
	ordinary := (&tailcfg.Node{Name: "smith.tailnet.ts.net."}).View()
	nameless := (&tailcfg.Node{}).View()
	if !nameless.Valid() {
		t.Fatal("nameless test node must be valid")
	}
	for _, query := range []string{".", "..."} {
		for _, node := range []tailcfg.NodeView{ordinary, nameless} {
			if nodeMatchesDNSName(node, query, false) {
				t.Fatalf("node %q claimed empty normalized query %q", node.Name(), query)
			}
		}
		nm := &netmap.NetworkMap{Peers: []tailcfg.NodeView{ordinary, nameless}}
		if _, known, err := localTailnetDNSAnswer(nm, query, "A"); err != nil || known {
			t.Fatalf("empty normalized query %q: known=%t err=%v", query, known, err)
		}
	}
	if nodeMatchesDNSName(nameless, "smith.tailnet.ts.net", false) {
		t.Fatal("nameless node matched an ordinary DNS name")
	}
}

func TestLocalTailnetDNSPeerScanAllocations(t *testing.T) {
	peer := (&tailcfg.Node{Name: "peer.example.ts.net.", Addresses: []netip.Prefix{netip.MustParsePrefix("100.70.0.9/32")}}).View()
	peers := make([]tailcfg.NodeView, 256)
	for i := range peers {
		peers[i] = peer
	}
	nm := &netmap.NetworkMap{Peers: peers}
	var known bool
	var err error
	allocs := testing.AllocsPerRun(100, func() {
		_, known, err = localTailnetDNSAnswer(nm, "missing.example.ts.net", "A")
	})
	if err != nil || known {
		t.Fatalf("unknown peer scan: known=%t err=%v", known, err)
	}
	t.Logf("peer scan allocated %.1f objects per lookup", allocs)
	if allocs != 0 {
		t.Fatalf("peer scan allocated %.1f objects per lookup; want 0", allocs)
	}
}

func TestTailnetLocalRecordsStayLocalAndCustomLocalNamesGoUpstream(t *testing.T) {
	node := (&tailcfg.Node{Name: "smith.example.ts.net.", Addresses: []netip.Prefix{netip.MustParsePrefix("100.70.0.2/32"), netip.MustParsePrefix("fd7a:115c:a1e0::2/128")}}).View()
	nm := &netmap.NetworkMap{Peers: []tailcfg.NodeView{node}, DNS: tailcfg.DNSConfig{ExtraRecords: []tailcfg.DNSRecord{{Name: "alias.example.test", Value: "100.70.0.3"}}}}
	for _, tc := range []struct{ name, kind, want string }{{"smith.example.ts.net", "A", "100.70.0.2"}, {"smith", "AAAA", "fd7a:115c:a1e0::2"}, {"ALIAS.example.test.", "A", "100.70.0.3"}} {
		packet, known, err := localTailnetDNSAnswer(nm, tc.name, tc.kind)
		if err != nil || !known {
			t.Fatalf("%+v: known=%t err=%v", tc, known, err)
		}
		ips, err := tailnetDNSAddresses(packet, tc.kind)
		if err != nil || len(ips) != 1 || ips[0].String() != tc.want {
			t.Fatalf("%+v: %v %v", tc, ips, err)
		}
	}
	_, known, err := localTailnetDNSAnswer(nm, "smith.local", "A")
	if known || err != nil {
		t.Fatalf("smith.local must use configured split route, not fabricated peer alias: known=%t %v", known, err)
	}
	packet, known, err := localTailnetDNSAnswer(nm, "alias.example.test", "AAAA")
	ips, parseErr := tailnetDNSAddresses(packet, "AAAA")
	if !known || err != nil || parseErr != nil || len(ips) != 0 {
		t.Fatalf("known A-only record must produce AAAA NODATA: %t %v %v %v", known, err, parseErr, ips)
	}
}
