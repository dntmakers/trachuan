package transport

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"
)

func TestDial_PublicRanges(t *testing.T) {
	prefixes := []string{"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12", "192.0.0.0/24", "192.0.2.0/24", "192.31.196.0/24", "192.52.193.0/24", "192.88.99.0/24", "192.168.0.0/16", "192.175.48.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4", "2001::/23", "2001:db8::/32", "2002::/16", "2620:4f:8000::/48", "3fff::/20"}
	for _, s := range prefixes {
		p := netip.MustParsePrefix(s)
		first := p.Masked().Addr()
		lastBytes := first.As16()
		bits := p.Bits()
		if first.Is4() {
			bits += 96
		}
		for i := bits; i < 128; i++ {
			lastBytes[i/8] |= byte(1 << (7 - i%8))
		}
		last := netip.AddrFrom16(lastBytes)
		if first.Is4() {
			last = last.Unmap()
		}
		for _, addr := range []netip.Addr{first, last} {
			if publicAddress(addr) {
				t.Errorf("%s admitted for %s", addr, s)
			}
		}
		outside := last.Next()
		if s == "224.0.0.0/4" || s == "240.0.0.0/4" || s == "3fff::/20" {
			outside = first.Prev()
		}
		if s != "240.0.0.0/4" && !publicAddress(outside) {
			t.Errorf("outside %s rejected for %s", outside, s)
		}
		if s == "240.0.0.0/4" && publicAddress(outside) {
			t.Errorf("outside %s admitted despite adjacent multicast", outside)
		}
	}
	if publicAddress(netip.Addr{}) {
		t.Error("invalid address admitted")
	}
	if publicAddress(netip.MustParseAddr("::ffff:192.31.196.1")) {
		t.Error("mapped excluded address admitted")
	}
}

func TestPublicAddress_Ranges(t *testing.T) {
	cases := map[string]bool{"8.8.8.8": true, "::ffff:8.8.8.8": true, "2606:4700:4700::1111": true, "0.1.2.3": false, "100.64.0.1": false, "192.0.0.1": false, "192.0.2.1": false, "198.18.0.1": false, "198.51.100.1": false, "203.0.113.1": false, "240.0.0.1": false, "2001::1": false, "2001:db8::1": false, "2002::1": false, "3fff::1": false, "fe80::1%en0": false, "::": false, "ff02::1": false}
	for addr, want := range cases {
		t.Run(addr, func(t *testing.T) {
			if got := publicAddress(netip.MustParseAddr(addr)); got != want {
				t.Fatalf("got %v, want %v", got, want)
			}
		})
	}
}

func TestFetch_EmptyDNSAnswer(t *testing.T) {
	dials := 0
	c, err := New(Config{UserAgent: "automated test bot", Resolve: func(context.Context, string) ([]netip.Addr, error) {
		return nil, nil
	}, Dial: func(context.Context, string, string) (net.Conn, error) {
		dials++
		return nil, errors.New("unexpected dial")
	}, Start: func(_ context.Context, start func() error) error { return start() }})
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Fetch(context.Background(), Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 100, MaxExpandedBytes: 100})
	if !errors.Is(err, ErrAddress) || dials != 0 || got.Sent {
		t.Fatalf("response %+v error %v dials %d", got, err, dials)
	}
}

func TestFetch_PeerMismatch(t *testing.T) {
	client, server := net.Pipe()
	defer func() { _ = server.Close() }()
	cfg := Config{UserAgent: "test-bot", Resolve: func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
	}, Dial: func(context.Context, string, string) (net.Conn, error) {
		return peerConn{client, &net.TCPAddr{IP: net.ParseIP("8.8.4.4"), Port: 443}}, nil
	}, Start: func(_ context.Context, f func() error) error { return f() }}
	c, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Fetch(context.Background(), Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 10, MaxExpandedBytes: 10})
	if !errors.Is(err, ErrPeer) || got.Sent {
		t.Fatalf("response %+v error %v", got, err)
	}
	p := make([]byte, 1)
	n, err := server.Read(p)
	if n != 0 || err == nil {
		t.Fatalf("server received %d bytes, error %v", n, err)
	}
}
