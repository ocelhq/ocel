package role

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/iam/types"

	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/platform/aws/account"
	"github.com/ocelhq/ocel/platform/aws/apierror"
	"github.com/ocelhq/ocel/platform/aws/naming"
)

const (
	Type = "aws:iam:Role"

	trustLambda   = `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"Service":"lambda.amazonaws.com"},"Action":"sts:AssumeRole"}]}`
	logPolicyName = "logs"
)

type Roles struct {
	account account.Account
	client  *iam.Client
}

func New(a account.Account) *Roles {
	return &Roles{account: a, client: iam.NewFromConfig(a.Config)}
}

func (r *Roles) Ensure(ctx context.Context, name string, tags map[string]string, logGroups []string) (arn string, err error) {
	var iamTags []types.Tag
	for key, value := range tags {
		iamTags = append(iamTags, types.Tag{Key: aws.String(key), Value: aws.String(value)})
	}
	_, err = r.client.CreateRole(ctx, &iam.CreateRoleInput{RoleName: &name, AssumeRolePolicyDocument: aws.String(trustLambda), Tags: iamTags})
	switch {
	case err == nil:
		progress.ReportCreated(ctx, Type, name)
	case !apierror.AlreadyExists(err):
		return "", apierror.Wrap(err, "create the role %s", name)
	default:
		if _, err := r.client.TagRole(ctx, &iam.TagRoleInput{RoleName: &name, Tags: iamTags}); err != nil {
			return "", apierror.Wrap(err, "tag the role %s", name)
		}
	}

	policy, err := r.writeLogsPolicy(logGroups)
	if err != nil {
		return "", err
	}
	_, err = r.client.PutRolePolicy(ctx, &iam.PutRolePolicyInput{RoleName: &name, PolicyName: aws.String(logPolicyName), PolicyDocument: &policy})
	if err != nil {
		return "", apierror.Wrap(err, "let the role %s write logs", name)
	}
	return fmt.Sprintf("arn:%s:iam::%s:role/%s", r.account.Partition, r.account.ID, name), nil
}

func (r *Roles) FindRepository(ctx context.Context, name string) (repository string, exists bool, err error) {
	found, err := r.client.ListRoleTags(ctx, &iam.ListRoleTagsInput{RoleName: &name})
	if apierror.IsNotFound(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, apierror.Wrap(err, "read the tags of the role %s", name)
	}
	for _, tag := range found.Tags {
		if aws.ToString(tag.Key) == naming.RepositoryTag {
			repository = aws.ToString(tag.Value)
		}
	}
	return repository, true, nil
}

func (r *Roles) Delete(ctx context.Context, name string) error {
	_, err := r.client.DeleteRolePolicy(ctx, &iam.DeleteRolePolicyInput{RoleName: &name, PolicyName: aws.String(logPolicyName)})
	if apierror.IgnoreNotFound(err) != nil {
		return apierror.Wrap(err, "delete the policy of the role %s", name)
	}
	_, err = r.client.DeleteRole(ctx, &iam.DeleteRoleInput{RoleName: &name})
	if apierror.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return apierror.Wrap(err, "delete the role %s", name)
	}
	progress.ReportDeleted(ctx, Type, name)
	return nil
}

func (r *Roles) writeLogsPolicy(logGroups []string) (string, error) {
	type statement struct {
		Effect   string
		Action   []string
		Resource []string
	}
	allow := statement{Effect: "Allow", Action: []string{"logs:CreateLogStream", "logs:PutLogEvents"}}
	for _, group := range logGroups {
		allow.Resource = append(allow.Resource, r.account.ARN("logs", "log-group:"+group+":*"))
	}
	raw, err := json.Marshal(struct {
		Version   string
		Statement []statement
	}{"2012-10-17", []statement{allow}})
	return string(raw), err
}
