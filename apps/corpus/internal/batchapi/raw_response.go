package batchapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

const (
	ReadNone           = "none"
	ReadMissingBody    = "missing_body"
	ReadError          = "read_error"
	ReadTransportError = "transport_error"
)

type RawResponse struct {
	Status         int
	Body           []byte
	RequestID      string
	ReadComplete   bool
	ReadErrorClass string
	BodyTooLarge   bool
}

func (s SDK) CreateRaw(ctx context.Context, requests []Request) ([]byte, int, error) {
	r, err := s.CreateResponse(ctx, requests)
	return r.Body, r.Status, err
}

func (s SDK) GetRaw(ctx context.Context, id string) ([]byte, int, error) {
	r, err := s.GetResponse(ctx, id)
	return r.Body, r.Status, err
}

func (s SDK) CreateResponse(ctx context.Context, requests []Request) (RawResponse, error) {
	raw := RawResponse{ReadErrorClass: ReadTransportError}
	body, err := createBody(requests)
	if err != nil {
		return raw, err
	}
	var discard []byte
	_, err = s.Client.Messages.Batches.New(ctx, anthropic.MessageBatchNewParams{}, option.WithRequestBody("application/json", body), option.WithResponseBodyInto(&discard), option.WithMaxRetries(0), option.WithMiddleware(captureResponse(&raw, captureBodyLimit(maxCaptureBytes))))
	return raw, err
}

func (s SDK) GetResponse(ctx context.Context, id string) (RawResponse, error) {
	raw := RawResponse{ReadErrorClass: ReadTransportError}
	var discard []byte
	_, err := s.Client.Messages.Batches.Get(ctx, id, anthropic.MessageBatchGetParams{}, option.WithResponseBodyInto(&discard), option.WithMaxRetries(0), option.WithMiddleware(captureResponse(&raw, captureBodyLimit(maxCaptureBytes))))
	return raw, err
}

func createBody(requests []Request) ([]byte, error) {
	body := []byte(`{"requests":[`)
	for i := range requests {
		params, err := requests[i].Encode()
		if err != nil {
			return nil, err
		}
		if i > 0 {
			body = append(body, ',')
		}
		id, err := json.Marshal(requests[i].CustomID)
		if err != nil {
			return nil, fmt.Errorf("encode batch custom ID: %w", err)
		}
		body = append(body, `{"custom_id":`...)
		body = append(body, id...)
		body = append(body, `,"params":`...)
		body = append(body, params...)
		body = append(body, '}')
	}
	return append(body, `]}`...), nil
}

func captureResponse(raw *RawResponse, limit int64) option.Middleware {
	return func(req *http.Request, next option.MiddlewareNext) (*http.Response, error) {
		response, err := next(req)
		*raw = RawResponse{ReadErrorClass: ReadTransportError}
		if response == nil {
			return nil, err
		}
		raw.Status = response.StatusCode
		raw.RequestID = responseRequestID(response.Header)
		raw.Body = []byte{}
		if response.Body == nil {
			response.Body = http.NoBody
			if err == nil {
				raw.ReadErrorClass = ReadMissingBody
				err = fmt.Errorf("provider response has no body")
			}
			return response, err
		}
		body, overflow, readErr := readBounded(response.Body, limit)
		_ = response.Body.Close()
		response.Body = http.NoBody
		switch {
		case overflow:
			raw.BodyTooLarge = true
			if err == nil {
				raw.ReadErrorClass = ReadError
			}
			return response, errors.Join(fmt.Errorf("%w: provider response body exceeds %d bytes", ErrCaptureTooLarge, limit), err, readErr)
		case err != nil:
		case readErr != nil:
			raw.ReadErrorClass = ReadError
			err = fmt.Errorf("read provider response body: %w", readErr)
		default:
			raw.ReadComplete, raw.ReadErrorClass = true, ReadNone
		}
		if body != nil {
			raw.Body = body
		}
		if raw.Status < 200 || raw.Status >= 300 {
			response.Body = io.NopCloser(bytes.NewReader(raw.Body))
		}
		return response, err
	}
}

func responseRequestID(h http.Header) string {
	values := h.Values("request-id")
	if len(values) != 1 || !validRequestID(values[0]) {
		return ""
	}
	return values[0]
}

func validRequestID(id string) bool {
	if id == "" || len(id) > 128 {
		return false
	}
	for _, c := range []byte(id) {
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

func GuardProviderError(err error) error { return guardProviderError(err) }

func guardProviderError(err error) error {
	if err == nil {
		return nil
	}
	var api *anthropic.Error
	if !errors.As(err, &api) {
		return err
	}
	fields, decodeErr := DecodeEvidenceObject([]byte(api.RawJSON()), "type", "error", "request_id")
	if decodeErr != nil {
		return fmt.Errorf("invalid provider error evidence")
	}
	if raw := fields["error"]; raw != nil {
		nested, nestedErr := DecodeEvidenceObject(raw, "type", "message", "details")
		if nestedErr != nil {
			return fmt.Errorf("invalid provider error evidence")
		}
		if details := nested["details"]; details != nil {
			if _, nestedErr = DecodeEvidenceObject(details, "error_code"); nestedErr != nil {
				return fmt.Errorf("invalid provider error evidence")
			}
		}
	}
	return err
}
