package transport

import (
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

var ErrWireTooLarge = errors.New("wire body too large")
var ErrExpandedTooLarge = errors.New("expanded body too large")
var ErrDecode = errors.New("invalid compressed body")
var ErrTransfer = errors.New("incomplete response transfer")

func readBody(response Response, resp *http.Response, wire *countReader, request Request) (Response, error) {
	if resp.StatusCode != 200 && resp.StatusCode != 404 && resp.StatusCode != 410 {
		_, err := io.Copy(io.Discard, wire)
		if wire.n > request.MaxWireBytes {
			response.Overrun = true
		}
		return response, bodyError(wire, request.MaxWireBytes, err)
	}
	encodings := resp.Header.Values("Content-Encoding")
	var reader io.Reader = wire
	var decodeErr error
	if len(encodings) > 1 {
		decodeErr = ErrEncoding
	} else {
		switch strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Encoding"))) {
		case "", "identity":
		case "gzip":
			gz, err := gzip.NewReader(wire)
			if err != nil {
				decodeErr = errors.Join(ErrDecode, err)
			} else {
				defer func() { _ = gz.Close() }()
				reader = gz
			}
		default:
			decodeErr = ErrEncoding
		}
	}
	if decodeErr == nil {
		expanded := &countReader{r: io.LimitReader(reader, request.MaxExpandedBytes+1)}
		body, err := io.ReadAll(expanded)
		response.ExpandedBytes = expanded.n
		if wire.n > request.MaxWireBytes {
			response.Overrun = true
			return response, errors.Join(ErrTooLarge, ErrWireTooLarge)
		}
		if expanded.n > request.MaxExpandedBytes {
			response.Overrun = true
			return response, errors.Join(ErrTooLarge, ErrExpandedTooLarge)
		}
		if err == nil {
			response.Body = body
			return response, nil
		}
		if reader == wire {
			return response, errors.Join(ErrTransfer, err)
		}
		decodeErr = errors.Join(ErrDecode, err)
	}
	_, drainErr := io.Copy(io.Discard, wire)
	if wire.n > request.MaxWireBytes {
		response.Overrun = true
	}
	if err := bodyError(wire, request.MaxWireBytes, drainErr); err != nil {
		return response, err
	}
	return response, decodeErr
}

func bodyError(wire *countReader, max int64, err error) error {
	if wire.n > max {
		return errors.Join(ErrTooLarge, ErrWireTooLarge)
	}
	if wire.err != nil {
		return fmt.Errorf("%w: %w", ErrTransfer, wire.err)
	}
	if err != nil {
		return fmt.Errorf("%w: %w", ErrTransfer, err)
	}
	return nil
}
