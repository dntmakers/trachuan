package evidence

import (
	"context"
	"fmt"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/build"
)

func membersFrom(inv build.Inventory, identityInventoryHash string) (members, error) {
	return build.ProjectionMembers(inv, identityInventoryHash)
}

func (s *Stage) loadMembers(ctx context.Context, env stage.Env, run stage.Run, record build.BuildRecord) (members, error) {
	if s.members != nil {
		return s.members(ctx, env, run)
	}
	inv, err := build.LoadInventory(ctx, s.querier(env), run, "relate")
	if err != nil {
		return members{}, fmt.Errorf("load membership inventory: %w", err)
	}
	return membersFrom(inv, record.IdentityInventoryHash)
}
