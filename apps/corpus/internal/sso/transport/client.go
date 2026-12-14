package transport

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/textproto"
	"strings"
	"sync/atomic"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sso/admission"
)

const AttemptTimeout = 30 * time.Second

var ErrTooLarge = errors.New("response too large")
var ErrEncoding = errors.New("unsupported content encoding")
var ErrProtocol = errors.New("invalid HTTP protocol")

type Config struct {
	UserAgent  string
	Resolve    func(context.Context, string) ([]netip.Addr, error)
	Dial       func(context.Context, string, string) (net.Conn, error)
	RootCAs    *x509.CertPool
	Start      func(context.Context, func() error) error
	BeginWrite func(context.Context, net.Conn) (func(), error)
	Now        func() time.Time
}
type Request struct {
	URL                            string
	MaxWireBytes, MaxExpandedBytes int64
}
type Response struct {
	Status                   int
	PartialHeaders           bool
	Header                   http.Header
	InterimHeaders           []http.Header
	RejectedHeaders          http.Header
	InterimRetryAfter        []string
	FinalRetryAfter          []string
	RetryAfter               []admission.RetryAfter
	Overrun                  bool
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
	if cfg.BeginWrite == nil {
		cfg.BeginWrite = admission.AcquireWrite
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Client{cfg: cfg}, nil
}

type sentConn struct {
	net.Conn
	sent   *atomic.Bool
	active *atomic.Bool
}

func (c sentConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	if n > 0 && c.active.Load() {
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
	ctx, cancel := context.WithTimeoutCause(ctx, AttemptTimeout, admission.ErrAttemptTimeout)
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
	var sent, writing atomic.Bool
	defer func() { response.Sent = sent.Load() }()
	defer func() {
		if resultErr != nil && ctx.Err() != nil {
			resultErr = errors.Join(resultErr, ctx.Err(), context.Cause(ctx))
		}
	}()
	conn, err := c.dial(ctx, "tcp", net.JoinHostPort(Host, "443"))
	if err != nil {
		return response, err
	}
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	tc := tls.Client(sentConn{Conn: conn, sent: &sent, active: &writing}, &tls.Config{ServerName: Host, RootCAs: c.cfg.RootCAs, MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}})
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
	release, err := c.cfg.BeginWrite(ctx, conn)
	if err != nil {
		return response, err
	}
	writing.Store(true)
	err = req.Write(tc)
	writing.Store(false)
	release()
	if err != nil {
		return response, fmt.Errorf("write request: %w", err)
	}
	const framingLimit int64 = 1 << 20
	limited := &io.LimitedReader{R: tc, N: framingLimit + 1}
	total := &countReader{r: limited}
	buffered := bufio.NewReaderSize(total, int(framingLimit)+1)
	var wire *countReader
	defer func() {
		framing := total.n - int64(buffered.Buffered())
		if wire != nil {
			framing -= wire.n
		}
		if framing > framingLimit || errors.Is(resultErr, http.ErrLineTooLong) {
			response.Overrun = true
			response.Body = nil
			resultErr = errors.Join(ErrTooLarge, resultErr)
		}
	}()
	var resp *http.Response
	for interim := 0; ; interim++ {
		remaining := framingLimit - (total.n - int64(buffered.Buffered()))
		rawHeaders, headerErr := peekResponseHeaders(buffered, remaining)
		if headerErr != nil {
			response.PartialHeaders = true
			response.RejectedHeaders = rawHeaders
			status := bufferedPartialStatus(buffered, remaining)
			values := rawHeaders.Values("Retry-After")
			if len(values) > 0 {
				receivedAt := c.cfg.Now()
				for _, value := range values {
					response.RetryAfter = append(response.RetryAfter, admission.RetryAfter{Value: value, ReceivedAt: receivedAt})
				}
			}
			if status >= 200 && status <= 599 {
				response.Status = status
				response.FinalRetryAfter = append(response.FinalRetryAfter, values...)
			} else if status >= 100 && status <= 199 {
				response.InterimRetryAfter = append(response.InterimRetryAfter, values...)
			}
			if errors.Is(headerErr, ErrTooLarge) {
				response.Overrun = true
				return response, headerErr
			}
			if ctx.Err() != nil && (errors.Is(headerErr, io.ErrClosedPipe) || errors.Is(headerErr, net.ErrClosed)) {
				return response, errors.Join(headerErr, ctx.Err())
			}
			if errors.Is(headerErr, io.EOF) || errors.Is(headerErr, io.ErrUnexpectedEOF) {
				return response, fmt.Errorf("read response: %w", headerErr)
			}
			var netErr net.Error
			if errors.As(headerErr, &netErr) {
				return response, fmt.Errorf("read response: %w", headerErr)
			}
			return response, errors.Join(ErrProtocol, headerErr)
		}
		statusBeforeParse := bufferedPartialStatus(buffered, remaining)
		response.RejectedHeaders = rawHeaders
		receivedAt := c.cfg.Now()
		for _, value := range rawHeaders.Values("Retry-After") {
			response.RetryAfter = append(response.RetryAfter, admission.RetryAfter{Value: value, ReceivedAt: receivedAt})
		}
		resp, err = http.ReadResponse(buffered, req)
		if err != nil {
			response.PartialHeaders = true
			response.RejectedHeaders = selectSafetyHeaders(rawHeaders)
			if statusBeforeParse >= 200 && statusBeforeParse <= 599 {
				response.Status = statusBeforeParse
				response.FinalRetryAfter = append(response.FinalRetryAfter, rawHeaders.Values("Retry-After")...)
			} else if statusBeforeParse >= 100 && statusBeforeParse <= 199 {
				response.InterimRetryAfter = append(response.InterimRetryAfter, rawHeaders.Values("Retry-After")...)
			}
			if limited.N == 0 {
				response.Overrun = true
				return response, errors.Join(ErrTooLarge, err)
			}
			if ctx.Err() != nil && (errors.Is(err, io.ErrClosedPipe) || errors.Is(err, net.ErrClosed)) {
				return response, errors.Join(err, ctx.Err())
			}
			var netErr net.Error
			if !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.As(err, &netErr) {
				return response, errors.Join(ErrProtocol, err)
			}
			return response, fmt.Errorf("read response: %w", err)
		}
		if resp.StatusCode >= 200 && resp.StatusCode <= 599 {
			response.Status = resp.StatusCode
			response.Header = rawHeaders
			response.RejectedHeaders = nil
			response.FinalRetryAfter = append(response.FinalRetryAfter, rawHeaders.Values("Retry-After")...)
		}
		if total.n-int64(buffered.Buffered()) > framingLimit {
			response.Overrun = true
			return response, ErrTooLarge
		}
		if response.Status != 0 {
			break
		}
		if resp.StatusCode >= 100 && resp.StatusCode <= 199 {
			response.InterimRetryAfter = append(response.InterimRetryAfter, rawHeaders.Values("Retry-After")...)
			if interim < 8 {
				response.InterimHeaders = append(response.InterimHeaders, rawHeaders)
				response.RejectedHeaders = nil
			}
		}
		if interim >= 8 && resp.StatusCode >= 100 && resp.StatusCode <= 199 {
			response.Overrun = true
		}
		if resp.StatusCode < 100 || resp.StatusCode > 199 || resp.StatusCode == 101 || interim >= 8 {
			return response, ErrProtocol
		}
	}
	limited.N += r.MaxWireBytes
	defer func() { _ = conn.Close(); _ = resp.Body.Close() }()
	response.Status = resp.StatusCode
	wire = &countReader{r: io.LimitReader(resp.Body, r.MaxWireBytes+1)}
	defer func() { response.WireBytes = wire.n }()
	return readBody(response, resp, wire, r)
}

func peekResponseHeaders(reader *bufio.Reader, limit int64) (http.Header, error) {
	lineStart := 0
	for n := 1; int64(n) <= limit; n++ {
		data, err := reader.Peek(n)
		if err != nil {
			if errors.Is(err, bufio.ErrBufferFull) {
				return bufferedPartialSafety(reader, limit), ErrTooLarge
			}
			return bufferedPartialSafety(reader, limit), err
		}
		if data[n-1] != '\n' {
			continue
		}
		if lineStart == 0 && !validResponseStatus(data[:n]) {
			return nil, ErrProtocol
		}
		length := n - lineStart
		if length == 1 || (length == 2 && data[n-2] == '\r') {
			p := textproto.NewReader(bufio.NewReader(bytes.NewReader(data)))
			if _, err = p.ReadLine(); err != nil {
				return nil, err
			}
			headers, err := p.ReadMIMEHeader()
			if err != nil {
				return partialSafetyHeaders(data), err
			}
			return http.Header(headers), nil
		}
		lineStart = n
	}
	return bufferedPartialSafety(reader, limit), ErrTooLarge
}

type countReader struct {
	r   io.Reader
	n   int64
	err error
}

func (r *countReader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	r.n += int64(n)
	if err != nil && !errors.Is(err, io.EOF) {
		r.err = err
	}
	return n, err
}
