package compute

import (
	"context"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"

	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/platform/aws/apierror"
)

const logRetentionDays = 30

type Logs struct {
	Client *cloudwatchlogs.Client
}

func NewLogs(cfg aws.Config) Logs {
	return Logs{Client: cloudwatchlogs.NewFromConfig(cfg)}
}

func (l Logs) EnsureGroups(ctx context.Context, names []string, tags map[string]string) error {
	for _, name := range names {
		_, err := l.Client.CreateLogGroup(ctx, &cloudwatchlogs.CreateLogGroupInput{LogGroupName: &name, Tags: tags})
		if apierror.AlreadyExists(err) {
			continue
		}
		if err != nil {
			return apierror.Wrap(err, "create the log group %s", name)
		}
		_, err = l.Client.PutRetentionPolicy(ctx, &cloudwatchlogs.PutRetentionPolicyInput{LogGroupName: &name, RetentionInDays: aws.Int32(logRetentionDays)})
		if err != nil {
			return apierror.Wrap(err, "expire the logs in %s", name)
		}
		progress.Change(ctx, "created log group %s", name)
	}
	return nil
}

func (l Logs) DeleteGroups(ctx context.Context, names []string) error {
	for _, name := range names {
		_, err := l.Client.DeleteLogGroup(ctx, &cloudwatchlogs.DeleteLogGroupInput{LogGroupName: &name})
		if apierror.IsNotFound(err) {
			continue
		}
		if err != nil {
			return apierror.Wrap(err, "delete the log group %s", name)
		}
		progress.Change(ctx, "deleted log group %s", name)
	}
	return nil
}
