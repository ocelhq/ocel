package control

import (
	"context"

	costv1 "github.com/ocelhq/ocel/pkg/proto/common/cost/v1"
	"github.com/ocelhq/ocel/pkg/provider"
)

func refuseTakingInventory(context.Context, provider.InventoryRequest) (*costv1.ResourceSet, error) {
	return nil, provider.RefuseNeedsRunner("taking a deploy's inventory")
}
