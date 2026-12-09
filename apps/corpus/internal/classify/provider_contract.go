package classify

import (
	"context"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
	"github.com/anthropics/anthropic-sdk-go/v2"
)

type providerGuard interface {
	CheckProviderCall(context.Context, bool) error
}

type GuardedClient struct {
	SDK   batchapi.SDK
	Guard providerGuard
}

func (c GuardedClient) AccountFingerprint() string { return c.SDK.AccountFingerprint() }

func (c GuardedClient) CountTokens(ctx context.Context, p anthropic.MessageNewParams) (int64, error) {
	if err := c.Guard.CheckProviderCall(ctx, true); err != nil {
		return 0, err
	}
	return c.SDK.CountTokens(ctx, p)
}

func (c GuardedClient) Create(ctx context.Context, requests []batchapi.Request) (anthropic.MessageBatch, error) {
	if err := c.Guard.CheckProviderCall(ctx, false); err != nil {
		return anthropic.MessageBatch{}, err
	}
	return c.SDK.Create(ctx, requests)
}

func (c GuardedClient) Get(ctx context.Context, id string) (anthropic.MessageBatch, error) {
	if err := c.Guard.CheckProviderCall(ctx, false); err != nil {
		return anthropic.MessageBatch{}, err
	}
	return c.SDK.Get(ctx, id)
}

func (c GuardedClient) CreateRaw(ctx context.Context, requests []batchapi.Request) ([]byte, int, error) {
	if err := c.Guard.CheckProviderCall(ctx, false); err != nil {
		return nil, 0, err
	}
	return c.SDK.CreateRaw(ctx, requests)
}

func (c GuardedClient) GetRaw(ctx context.Context, id string) ([]byte, int, error) {
	if err := c.Guard.CheckProviderCall(ctx, false); err != nil {
		return nil, 0, err
	}
	return c.SDK.GetRaw(ctx, id)
}

func (c GuardedClient) CreateResponse(ctx context.Context, requests []batchapi.Request) (batchapi.RawResponse, error) {
	if err := c.Guard.CheckProviderCall(ctx, false); err != nil {
		return batchapi.RawResponse{ReadErrorClass: batchapi.ReadTransportError}, err
	}
	return c.SDK.CreateResponse(ctx, requests)
}

func (c GuardedClient) GetResponse(ctx context.Context, id string) (batchapi.RawResponse, error) {
	if err := c.Guard.CheckProviderCall(ctx, false); err != nil {
		return batchapi.RawResponse{ReadErrorClass: batchapi.ReadTransportError}, err
	}
	return c.SDK.GetResponse(ctx, id)
}

func (c GuardedClient) StreamResults(ctx context.Context, id string, visit func(batchapi.Result) error) error {
	if err := c.Guard.CheckProviderCall(ctx, false); err != nil {
		return err
	}
	return c.SDK.StreamResults(ctx, id, visit)
}

func (c GuardedClient) StreamPages(ctx context.Context, visit func([]anthropic.MessageBatch, string) error) error {
	if err := c.Guard.CheckProviderCall(ctx, false); err != nil {
		return err
	}
	return c.SDK.StreamPages(ctx, visit)
}

func (c GuardedClient) Cancel(ctx context.Context, id string) error {
	if err := c.Guard.CheckProviderCall(ctx, false); err != nil {
		return err
	}
	return c.SDK.Cancel(ctx, id)
}
