//go:build !ort

package onnx

import (
	"context"
)

type Model struct{}

func OpenBytes([]byte, Options) (*Model, error) { return nil, ErrNativeUnavailable }

func (*Model) Embed(context.Context, []int64) ([]float32, error) { return nil, ErrNativeUnavailable }

func (*Model) Dimensions() int { return 0 }

func (*Model) Close() error { return nil }

func Version() (string, error) { return "", ErrNativeUnavailable }

func LibraryVersion(string) (string, error) { return "", ErrNativeUnavailable }
