package bucket

import (
	"github.com/ocelhq/ocel/pkg/arch"
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/platform/aws/provider/component"
	awsports "github.com/ocelhq/ocel/platform/aws/provider/ports"
)

func inventory(tree component.InventoryTree, scope string, at component.Stack, declared []provider.Resource) error {
	for _, resource := range declared {
		names, err := NamesFor(at, resource.Name)
		if err != nil {
			return err
		}
		tree.Add(scope, awsports.TerraformS3Bucket, resource.Name, map[string]any{}, names.bucket())
		tree.Add(scope, awsports.TerraformLambdaFunction, resource.Name+"-"+uploadCompleterSuffix, map[string]any{
			"runtime":           uploadCompleterRuntime,
			"memory_size":       awsports.LambdaDefaultMemoryMB,
			"timeout":           uploadCompleterTimeoutSeconds,
			"architectures":     []any{arch.X8664},
			"ephemeral_storage": map[string]any{"size": awsports.LambdaDefaultEphemeralMB},
		}, names.completer())
		tree.Add(scope, awsports.TerraformLogGroup, resource.Name+"-"+uploadCompleterSuffix, map[string]any{"retention_in_days": component.LambdaLogRetentionDays}, names.completerLogGroup())
	}
	return nil
}
