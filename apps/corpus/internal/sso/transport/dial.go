package transport

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
)

var ErrAddress = errors.New("unsafe address")
var ErrPeer = errors.New("unexpected peer")

func publicAddress(addr netip.Addr) bool {
	if !addr.IsValid() || addr.Zone() != "" {
		return false
	}
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() || addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast() {
		return false
	}
	ranges := []string{"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12", "192.0.0.0/24", "192.0.2.0/24", "192.31.196.0/24", "192.52.193.0/24", "192.88.99.0/24", "192.168.0.0/16", "192.175.48.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4", "2001::/23", "2001:db8::/32", "2002::/16", "2620:4f:8000::/48", "3fff::/20"}
	for _, s := range ranges {
		if netip.MustParsePrefix(s).Contains(addr) {
			return false
		}
	}
	return !addr.Is6() || netip.MustParsePrefix("2000::/3").Contains(addr)
}

func (c *Client) dial(ctx context.Context, _, _ string) (net.Conn, error) {
	addrs, err := c.cfg.Resolve(ctx, Host)
	if err != nil {
		return nil, fmt.Errorf("resolve: %w", err)
	}
	if len(addrs) == 0 {
		return nil, ErrAddress
	}
	for _, addr := range addrs {
		if !publicAddress(addr) {
			return nil, ErrAddress
		}
	}
	addr := addrs[0].Unmap()
	conn, err := c.cfg.Dial(ctx, "tcp", net.JoinHostPort(addr.String(), "443"))
	if err != nil {
		return nil, fmt.Errorf("dial: %w", err)
	}
	peer, err := netip.ParseAddrPort(conn.RemoteAddr().String())
	if err != nil || peer.Addr().Zone() != "" || peer.Addr().Unmap() != addr || peer.Port() != 443 || !publicAddress(peer.Addr()) {
		_ = conn.Close()
		return nil, ErrPeer
	}
	return conn, nil
}
