package lawreview

import (
	"context"
	"testing"
)

func TestFreeze_RejectsInvalidConfiguration(t *testing.T) {
	if snapshot, err := Freeze(context.Background(), Release{}, nil, Config{}); err == nil || snapshot != nil {
		t.Fatalf("invalid configuration accepted: %v %v", snapshot, err)
	}
}
