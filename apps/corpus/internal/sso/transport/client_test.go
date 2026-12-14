package transport

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"
)

func TestFetch_AddressAndAdmission(t *testing.T) {
	for _, addr := range []string{"127.0.0.1", "10.0.0.1", "100.64.0.1", "192.0.2.1", "2001:db8::1", "::1"} {
		t.Run(addr, func(t *testing.T) {
			calls := 0
			c, err := New(Config{UserAgent: "honest-bot", Resolve: func(context.Context, string) ([]netip.Addr, error) {
				return []netip.Addr{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr(addr)}, nil
			}, Dial: func(context.Context, string, string) (net.Conn, error) {
				calls++
				return nil, errors.New("unexpected dial")
			}, Start: func(_ context.Context, f func() error) error { return f() }})
			if err != nil {
				t.Fatal(err)
			}
			r, err := c.Fetch(context.Background(), Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 100, MaxExpandedBytes: 100})
			if !errors.Is(err, ErrAddress) || calls != 0 || r.Sent {
				t.Fatalf("response %+v, error %v, dials %d", r, err, calls)
			}
		})
	}
}

func TestFetch_StartCallbackFailure(t *testing.T) {
	denied := errors.New("denied")
	calls := 0
	c, err := New(Config{UserAgent: "test-bot", Resolve: func(context.Context, string) ([]netip.Addr, error) {
		calls++
		return nil, errors.New("unexpected resolve")
	}, Start: func(_ context.Context, f func() error) error {
		if err := f(); err != nil {
			return err
		}
		return denied
	}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Fetch(context.Background(), Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 10, MaxExpandedBytes: 10})
	if !errors.Is(err, denied) || got.Sent || calls != 0 {
		t.Fatalf("response %+v error %v calls %d", got, err, calls)
	}
}

func TestFetch_StartFailure(t *testing.T) {
	denied := errors.New("denied")
	called := 0
	c, err := New(Config{UserAgent: "honest-bot", Start: func(context.Context, func() error) error { called++; return denied }})
	if err != nil {
		t.Fatal(err)
	}
	r, err := c.Fetch(context.Background(), Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 100, MaxExpandedBytes: 100})
	if !errors.Is(err, denied) || r.Sent || called != 1 {
		t.Fatalf("response %+v error %v calls %d", r, err, called)
	}
}
