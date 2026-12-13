package account

import (
	"context"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/sts"

	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/platform/aws/apierror"
)

type Account struct {
	ID        string
	Partition string
	Region    string
	Config    aws.Config
}

func (a Account) ShortID() string { return a.ID[:4] + "…" + a.ID[len(a.ID)-4:] }

func Open(ctx context.Context) (Account, error) {
	cfg, err := config.LoadDefaultConfig(ctx, config.WithServiceOptions(traceCalls(ctx)))
	if err != nil {
		return Account{}, apierror.Wrap(err, "read the AWS configuration")
	}
	if cfg.Region == "" {
		return Account{}, failure.New(failure.RegionMissing, "no AWS region is set").WithHint("set AWS_REGION, or run aws configure")
	}

	identity, err := sts.NewFromConfig(cfg).GetCallerIdentity(ctx, nil)
	if err != nil {
		return Account{}, apierror.Wrap(err, "sign in to AWS")
	}
	return Account{
		ID:        aws.ToString(identity.Account),
		Partition: strings.Split(aws.ToString(identity.Arn), ":")[1],
		Region:    cfg.Region,
		Config:    cfg,
	}, nil
}

func (a Account) ARN(service, resource string) string {
	return strings.Join([]string{"arn", a.Partition, service, a.Region, a.ID, resource}, ":")
}
