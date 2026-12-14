package transport

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync/atomic"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sso/admission"
)

const AttemptTimeout = 30 * time.Second

var ErrTooLarge = errors.New("response too large")
var ErrEncoding = errors.New("unsupported content encoding")

type Config struct {
	UserAgent string
	Resolve   func(context.Context, string) ([]netip.Addr, error)
	Dial      func(context.Context, string, string) (net.Conn, error)
	RootCAs   *x509.CertPool
	Start     func(context.Context, func() error) error
}
type Request struct {
	URL                            string
	MaxWireBytes, MaxExpandedBytes int64
}
type Response struct {
	Status                   int
	Header                   map[string]string
	Body                     []byte
	WireBytes, ExpandedBytes int64
	Sent                     bool
}
type Client struct{ cfg Config }

func New(cfg Config) (*Client, error) {
	agent := strings.ToLower(cfg.UserAgent)
	if len(cfg.UserAgent) < 1 || len(cfg.UserAgent) > 200 || strings.TrimSpace(cfg.UserAgent) != cfg.UserAgent || (!strings.Contains(agent, "automated") && !strings.Contains(agent, "bot")) {
		return nil, errors.New("invalid user agent")
	}
	for _, token := range []string{"mozilla", "applewebkit", "gecko", "chrome/", "safari/", "firefox/", "edg/", "opera"} {
		if strings.Contains(agent, token) {
			return nil, errors.New("invalid user agent")
		}
	}
	for i := range len(cfg.UserAgent) {
		if cfg.UserAgent[i] < 32 || cfg.UserAgent[i] > 126 {
			return nil, errors.New("invalid user agent")
		}
	}
	if cfg.Resolve == nil {
		cfg.Resolve = func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		}
	}
	if cfg.Dial == nil {
		cfg.Dial = (&net.Dialer{}).DialContext
	}
	if cfg.Start == nil {
		cfg.Start = admission.Start
	}
	return &Client{cfg: cfg}, nil
}

type sentConn struct {
	net.Conn
	sent *atomic.Bool
}

func (c sentConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	if n > 0 {
		c.sent.Store(true)
	}
	return n, err
}

type fetchResult struct {
	response Response
	err      error
}

func (c *Client) Fetch(ctx context.Context, r Request) (Response, error) {
	if _, err := Route(r.URL); err != nil {
		return Response{}, err
	}
	if r.MaxWireBytes <= 0 || r.MaxWireBytes > 20000000 || r.MaxExpandedBytes <= 0 || r.MaxExpandedBytes > 20000000 {
		return Response{}, errors.New("invalid byte limits")
	}
	ctx, cancel := context.WithTimeout(ctx, AttemptTimeout)
	defer cancel()
	ready := make(chan bool, 1)
	result := make(chan fetchResult, 1)
	var initiated atomic.Bool
	err := c.cfg.Start(ctx, func() error {
		if !initiated.CompareAndSwap(false, true) {
			return errors.New("start already initiated")
		}
		go func() {
			if <-ready {
				response, err := c.fetch(ctx, r)
				result <- fetchResult{response, err}
			}
		}()
		return nil
	})
	if err != nil {
		if initiated.Load() {
			ready <- false
		}
		return Response{}, err
	}
	if !initiated.Load() {
		return Response{}, errors.New("start did not initiate")
	}
	ready <- true
	v := <-result
	return v.response, v.err
}

func (c *Client) fetch(ctx context.Context, r Request) (response Response, resultErr error) {
	var sent atomic.Bool
	defer func() { response.Sent = sent.Load() }()
	defer func() {
		if resultErr != nil && ctx.Err() != nil {
			resultErr = ctx.Err()
		}
	}()
	conn, err := c.dial(ctx, "tcp", net.JoinHostPort(Host, "443"))
	if err != nil {
		return response, err
	}
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	tc := tls.Client(conn, &tls.Config{ServerName: Host, RootCAs: c.cfg.RootCAs, MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}})
	if err = tc.HandshakeContext(ctx); err != nil {
		return response, fmt.Errorf("TLS handshake: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.URL, nil)
	if err != nil {
		return response, fmt.Errorf("request: %w", err)
	}
	req.Close = true
	req.Header.Set("User-Agent", c.cfg.UserAgent)
	req.Header.Set("Accept", "text/html,text/plain;q=0.9")
	req.Header.Set("Accept-Language", "en")
	req.Header.Set("Accept-Encoding", "gzip")
	if err = req.Write(sentConn{Conn: tc, sent: &sent}); err != nil {
		return response, fmt.Errorf("write request: %w", err)
	}
	totalLimit := r.MaxWireBytes + (1 << 20)
	total := &countReader{r: io.LimitReader(tc, totalLimit+1)}
	defer func() {
		if total.n > totalLimit || errors.Is(resultErr, http.ErrLineTooLong) {
			response.Body = nil
			resultErr = errors.Join(ErrTooLarge, resultErr)
		}
	}()
	resp, err := http.ReadResponse(bufio.NewReader(total), req)
	if err != nil {
		return response, fmt.Errorf("read response: %w", err)
	}
	defer func() { _ = conn.Close(); _ = resp.Body.Close() }()
	response.Status = resp.StatusCode
	response.Header = make(map[string]string)
	for _, name := range []string{"content-type", "content-length", "content-encoding", "etag", "last-modified", "cache-control", "expires", "date", "age", "vary", "retry-after", "location", "server", "via"} {
		values := resp.Header.Values(name)
		if len(values) > 0 {
			v := values[0]
			if len(v) > 2048 {
				v = v[:2048]
			}
			response.Header[name] = v
		}
	}
	wire := &countReader{r: io.LimitReader(resp.Body, r.MaxWireBytes+1)}
	defer func() { response.WireBytes = wire.n }()
	var reader io.Reader = wire
	if len(resp.Header.Values("Content-Encoding")) > 1 {
		return response, ErrEncoding
	}
	switch strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Encoding"))) {
	case "", "identity":
	case "gzip":
		gz, e := gzip.NewReader(wire)
		if e != nil {
			if wire.n > r.MaxWireBytes {
				return response, ErrTooLarge
			}
			return response, fmt.Errorf("gzip: %w", e)
		}
		defer func() { _ = gz.Close() }()
		reader = gz
	default:
		return response, ErrEncoding
	}
	expanded := &countReader{r: io.LimitReader(reader, r.MaxExpandedBytes+1)}
	body, err := io.ReadAll(expanded)
	response.ExpandedBytes = expanded.n
	if wire.n > r.MaxWireBytes || expanded.n > r.MaxExpandedBytes {
		return response, ErrTooLarge
	}
	if err != nil {
		return response, fmt.Errorf("read response: %w", err)
	}
	response.Body = body
	return response, nil
}

type countReader struct {
	r io.Reader
	n int64
}

func (r *countReader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	r.n += int64(n)
	return n, err
}
