package kv

import (
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/platform/aws/provider/component"
	awsports "github.com/ocelhq/ocel/platform/aws/provider/ports"
)

func inventory(tree component.InventoryTree, scope string, at component.Stack, declared []provider.Resource) error {
	for _, resource := range declared {
		args, err := translateKV(resource.Name, resource.KV)
		if err != nil {
			return err
		}
		names, err := NamesFor(at, resource.Name, args.Family)
		if err != nil {
			return err
		}
		tree.Add(scope, awsports.TerraformElastiCacheReplicationGroup, resource.Name, map[string]any{
			"engine":                     args.Engine,
			"engine_version":             args.EngineVersion,
			"node_type":                  args.NodeType,
			"num_cache_clusters":         args.NumCacheClusters,
			"automatic_failover_enabled": args.AutomaticFailoverEnabled,
			"multi_az_enabled":           args.MultiAZEnabled,
			"snapshot_retention_limit":   args.SnapshotRetentionLimit,
		}, names.replicationGroup())
		tree.Add(scope, awsports.TerraformElastiCacheParameterGroup, resource.Name, map[string]any{"family": args.Family}, names.parameterGroup())
		tree.Add(scope, awsports.TerraformElastiCacheSubnetGroup, resource.Name, map[string]any{}, names.subnetGroup())
		tree.AddPlain(scope, awsports.TerraformSSMParameter, resource.Name, map[string]any{"type": "SecureString"})
	}
	return nil
}
