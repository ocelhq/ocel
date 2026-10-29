package topic

import (
	"context"
	"fmt"

	awsports "github.com/ocelhq/ocel/platform/aws/provider/ports"

	"github.com/pulumi/pulumi/sdk/v3/go/auto"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"

	"github.com/ocelhq/ocel/pkg/naming"
	variablestorev1 "github.com/ocelhq/ocel/pkg/proto/provider/variablestore/v1"
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/platform/aws/provider/component"
	"github.com/ocelhq/ocel/platform/aws/provider/credential"
	"github.com/ocelhq/ocel/platform/aws/provider/queues"
)

type StateTable struct {
	Name   string
	ARN    string
	Region string
}

func TableOf(at component.Stack) StateTable {
	return StateTable{Name: at.StateTable, ARN: at.StateTableARN, Region: at.Region}
}

func New() component.Component {
	return component.Component{
		Types:      []provider.BindingType{provider.BindingTopic},
		Declare:    Declare,
		Collect:    Collect,
		Credential: credential.Topic,
		Inventory: func(tree component.InventoryTree, scope string, at component.Stack, declared []provider.Resource) error {
			topics, err := Of(NamesAt(at), declared)
			if err != nil {
				return err
			}
			Inventory(tree, scope, topics)
			return nil
		},
	}
}

func NamesAt(at component.Stack) queues.Names {
	return queues.Names{Namespace: at.Namespace, Project: at.Project, Env: at.Env}
}

func Declare(ctx *pulumi.Context, at component.Stack, declared []provider.Resource) error {
	everyTopic, err := Of(NamesAt(at), at.Resources)
	if err != nil {
		return err
	}
	visibility := func(queue Queue) int { return VisibilitySeconds(everyTopic, queue) }
	topics, err := Of(NamesAt(at), declared)
	if err != nil {
		return err
	}
	for _, topic := range topics {
		if err := Register(ctx, topic, visibility, component.Tags(naming.KindTopic, "", map[string]string{component.TagResource: topic.Resource.Declared})); err != nil {
			return fmt.Errorf("declare %s: %w", topic.Resource.Declared, err)
		}
	}
	return nil
}

func Collect(_ context.Context, at component.Stack, declared provider.Resource, _ auto.OutputMap) (*variablestorev1.PublishedBinding, error) {
	binding, err := CollectBinding(TableOf(at), NamesAt(at), declared)
	if err != nil {
		return nil, err
	}
	return &variablestorev1.PublishedBinding{Binding: binding}, nil
}

func Inventory(tree component.InventoryTree, scope string, topics Topics) {
	for _, topic := range topics {
		if topic.SNS != "" {
			tree.AddPlain(scope, awsports.TerraformSNSTopic, topic.Resource.Declared, map[string]any{"fifo_topic": topic.Spec.Ordered})
		}
		for _, queue := range topic.Queues {
			tree.AddPlain(scope, awsports.TerraformSQSQueue, queue.Topic+"/"+queue.Consumer.Name, map[string]any{"fifo_queue": queue.FIFO})
			tree.AddPlain(scope, awsports.TerraformSQSQueue, queue.Topic+"/"+queue.Consumer.Name+"/dead-letters", map[string]any{"fifo_queue": queue.FIFO})
		}
	}
}
