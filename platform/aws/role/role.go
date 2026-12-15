package role

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/iam/types"

	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/pkg/resource"
	"github.com/ocelhq/ocel/platform/aws/account"
	"github.com/ocelhq/ocel/platform/aws/apierror"
	"github.com/ocelhq/ocel/platform/aws/iampolicy"
	"github.com/ocelhq/ocel/platform/aws/naming"
)

const (
	roleType    = "aws:iam:Role"
	trustLambda = `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"Service":"lambda.amazonaws.com"},"Action":"sts:AssumeRole"}]}`
	policyName  = "access"
)

type Access struct {
	LogGroups []string
	Files     *Files
}

type Files struct {
	Bucket          string
	Prefix          string
	DistributionARN string
}

type Roles struct {
	account account.Account
	client  *iam.Client
}

func New(a account.Account) *Roles {
	return &Roles{account: a, client: iam.NewFromConfig(a.Config)}
}

func (r *Roles) Claim(ctx context.Context, app provider.AppID, tags map[string]string) (arn string, err error) {
	name, path := naming.Role(app, r.account.Region), naming.RolePath(app, r.account.Region)
	var iamTags []types.Tag
	for key, value := range tags {
		iamTags = append(iamTags, types.Tag{Key: aws.String(key), Value: aws.String(value)})
	}
	_, err = r.client.CreateRole(ctx, &iam.CreateRoleInput{RoleName: &name, Path: &path, AssumeRolePolicyDocument: aws.String(trustLambda), Tags: iamTags})
	switch {
	case err == nil:
		progress.ReportCreated(ctx, roleType, name)
	case !apierror.AlreadyExists(err):
		return "", apierror.Wrap(err, "create the role %s", name)
	default:
		if _, err := r.client.TagRole(ctx, &iam.TagRoleInput{RoleName: &name, Tags: iamTags}); err != nil {
			return "", apierror.Wrap(err, "tag the role %s", name)
		}
	}

	return fmt.Sprintf("arn:%s:iam::%s:role%s%s", r.account.Partition, r.account.ID, path, name), nil
}

func (r *Roles) Grant(ctx context.Context, app provider.AppID, access Access) error {
	return r.ensurePolicy(ctx, naming.Role(app, r.account.Region), access)
}

func (r *Roles) FindProject(ctx context.Context, project provider.ProjectID) (provider.Project, error) {
	var found provider.Project
	pages := iam.NewListRolesPaginator(r.client, &iam.ListRolesInput{PathPrefix: aws.String(naming.RolesPath(project, r.account.Region))})
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return provider.Project{}, apierror.Wrap(err, "look up %s", project)
		}
		for _, listed := range page.Roles {
			tags, err := r.client.ListRoleTags(ctx, &iam.ListRoleTagsInput{RoleName: listed.RoleName})
			if apierror.IsNotFound(err) {
				continue
			}
			if err != nil {
				return provider.Project{}, apierror.Wrap(err, "read the tags of the role %s", aws.ToString(listed.RoleName))
			}
			found.Apps = append(found.Apps, naming.AppOfRole(project, aws.ToString(listed.Path)))
			found.Repository = repositoryIn(tags.Tags)
		}
	}
	return found, nil
}

func repositoryIn(tags []types.Tag) provider.Repository {
	values := map[string]string{}
	for _, tag := range tags {
		values[aws.ToString(tag.Key)] = aws.ToString(tag.Value)
	}
	return naming.RepositoryIn(values)
}

func (r *Roles) ListResources(ctx context.Context, app provider.AppID) ([]resource.Resource, error) {
	name := naming.Role(app, r.account.Region)
	_, err := r.client.GetRole(ctx, &iam.GetRoleInput{RoleName: &name})
	if apierror.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, apierror.Wrap(err, "read the role %s", name)
	}
	return []resource.Resource{resource.New(roleType, name)}, nil
}

func (r *Roles) Delete(ctx context.Context, app provider.AppID) error {
	name := naming.Role(app, r.account.Region)
	policies, err := r.client.ListRolePolicies(ctx, &iam.ListRolePoliciesInput{RoleName: &name})
	if apierror.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return apierror.Wrap(err, "list the policies of the role %s", name)
	}
	for _, policy := range policies.PolicyNames {
		_, err := r.client.DeleteRolePolicy(ctx, &iam.DeleteRolePolicyInput{RoleName: &name, PolicyName: &policy})
		if apierror.IgnoreNotFound(err) != nil {
			return apierror.Wrap(err, "delete the policy of the role %s", name)
		}
	}
	_, err = r.client.DeleteRole(ctx, &iam.DeleteRoleInput{RoleName: &name})
	if apierror.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return apierror.Wrap(err, "delete the role %s", name)
	}
	progress.ReportDeleted(ctx, roleType, name)
	return nil
}

func (r *Roles) ensurePolicy(ctx context.Context, name string, access Access) error {
	var logs []string
	for _, group := range access.LogGroups {
		logs = append(logs, r.account.ARN("logs", "log-group:"+group+":*"))
	}
	statements := []iampolicy.Statement{{Action: []string{"logs:CreateLogStream", "logs:PutLogEvents"}, Resource: logs}}
	if access.Files != nil {
		bucket := fmt.Sprintf("arn:%s:s3:::%s", r.account.Partition, access.Files.Bucket)
		statements = append(statements,
			iampolicy.Statement{Action: []string{"s3:GetObject", "s3:PutObject"}, Resource: []string{bucket + "/" + access.Files.Prefix + "*"}},
			iampolicy.Statement{
				Action:    []string{"s3:ListBucket"},
				Resource:  []string{bucket},
				Condition: iampolicy.Condition{"StringLike": {"s3:prefix": access.Files.Prefix + "*"}},
			},
			iampolicy.Statement{Action: []string{"cloudfront:CreateInvalidation"}, Resource: []string{access.Files.DistributionARN}},
		)
	}
	policy, err := iampolicy.Write(statements...)
	if err != nil {
		return err
	}
	_, err = r.client.PutRolePolicy(ctx, &iam.PutRolePolicyInput{RoleName: &name, PolicyName: aws.String(policyName), PolicyDocument: &policy})
	return apierror.Wrap(err, "write the policy of the role %s", name)
}
