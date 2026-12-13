package compute

import (
	"context"
	"slices"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"

	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/resource"
	"github.com/ocelhq/ocel/platform/aws/apierror"
)

const (
	logGroupType     = "aws:logs:LogGroup"
	logRetentionDays = 30
)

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
		progress.ReportCreated(ctx, logGroupType, name)
	}
	return nil
}

func (l Logs) ListGroups(ctx context.Context, names []string) (groups []resource.Resource, err error) {
	for _, name := range names {
		found, err := l.Client.DescribeLogGroups(ctx, &cloudwatchlogs.DescribeLogGroupsInput{LogGroupNamePrefix: &name})
		if err != nil {
			return nil, apierror.Wrap(err, "look for the log group %s", name)
		}
		if slices.ContainsFunc(found.LogGroups, func(group types.LogGroup) bool { return aws.ToString(group.LogGroupName) == name }) {
			groups = append(groups, resource.New(logGroupType, name))
		}
	}
	return groups, nil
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
		progress.ReportDeleted(ctx, logGroupType, name)
	}
	return nil
}
