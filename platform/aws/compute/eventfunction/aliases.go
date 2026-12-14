package eventfunction

import (
	"cmp"
	"context"
	"net/url"
	"slices"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/lambda/types"

	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/platform/aws/apierror"
	"github.com/ocelhq/ocel/platform/aws/compute"
	"github.com/ocelhq/ocel/platform/aws/naming"
)

const secretVariable = "OCEL_EDGE_SECRET"

func (f *Functions) createReleaseURL(ctx context.Context, p compute.Package, version string) error {
	name := naming.Function(p.Build.App)
	_, err := f.client.CreateAlias(ctx, &lambda.CreateAliasInput{FunctionName: &name, Name: &p.Build.Release, FunctionVersion: &version})
	if err != nil {
		return apierror.Wrap(err, "create the alias %s of %s", p.Build.Release, name)
	}
	if _, err = f.createURL(ctx, name, p.Build.Release); err != nil {
		_ = f.deleteAlias(context.WithoutCancel(ctx), name, p.Build.Release)
	}
	return err
}

func (f *Functions) EdgeReleases(ctx context.Context, app provider.AppID) (map[string]compute.EdgeRelease, error) {
	name := naming.Function(app)
	aliases, err := f.listAliases(ctx, name)
	if err != nil {
		return nil, err
	}
	releases := map[string]compute.EdgeRelease{}
	newest, _ := splitReleases(aliases, compute.MostEdgeReleases)
	for _, alias := range newest {
		address, err := f.client.GetFunctionUrlConfig(ctx, &lambda.GetFunctionUrlConfigInput{FunctionName: &name, Qualifier: alias.Name})
		if err != nil {
			return nil, apierror.Wrap(err, "read the URL of %s", aws.ToString(alias.Name))
		}
		parsed, err := url.Parse(aws.ToString(address.FunctionUrl))
		if err != nil {
			return nil, err
		}
		config, err := f.client.GetFunctionConfiguration(ctx, &lambda.GetFunctionConfigurationInput{FunctionName: &name, Qualifier: alias.Name})
		if err != nil {
			return nil, apierror.Wrap(err, "read the configuration of %s", aws.ToString(alias.Name))
		}
		releases[aws.ToString(alias.Name)] = compute.EdgeRelease{Host: parsed.Host, Secret: config.Environment.Variables[secretVariable]}
	}
	return releases, nil
}

func (f *Functions) listAliases(ctx context.Context, name string) ([]types.AliasConfiguration, error) {
	var aliases []types.AliasConfiguration
	pages := lambda.NewListAliasesPaginator(f.client, &lambda.ListAliasesInput{FunctionName: &name})
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return nil, apierror.Wrap(err, "list the aliases of %s", name)
		}
		aliases = append(aliases, page.Aliases...)
	}
	return aliases, nil
}

func splitReleases(aliases []types.AliasConfiguration, keep int) (newest, old []types.AliasConfiguration) {
	releases := slices.DeleteFunc(slices.Clone(aliases), func(alias types.AliasConfiguration) bool { return aws.ToString(alias.Name) == liveAlias })
	slices.SortFunc(releases, func(a, b types.AliasConfiguration) int {
		return cmp.Compare(number(aws.ToString(b.FunctionVersion)), number(aws.ToString(a.FunctionVersion)))
	})
	keep = min(keep, len(releases))
	return releases[:keep], releases[keep:]
}

func (f *Functions) deleteOldAliases(ctx context.Context, name string, keep int, behindEdge bool) (kept []types.AliasConfiguration, err error) {
	aliases, err := f.listAliases(ctx, name)
	if err != nil {
		return nil, err
	}
	if behindEdge {
		kept, _ = splitReleases(aliases, min(keep, compute.MostEdgeReleases))
	} else {
		kept = slices.DeleteFunc(slices.Clone(aliases), func(alias types.AliasConfiguration) bool { return aws.ToString(alias.Name) != liveAlias })
	}
	for _, alias := range aliases {
		isKept := func(one types.AliasConfiguration) bool { return aws.ToString(one.Name) == aws.ToString(alias.Name) }
		if slices.ContainsFunc(kept, isKept) {
			continue
		}
		if err := f.deleteAlias(ctx, name, aws.ToString(alias.Name)); err != nil {
			return nil, err
		}
	}
	return kept, nil
}

func (f *Functions) deleteAlias(ctx context.Context, name, alias string) error {
	_, err := f.client.DeleteFunctionUrlConfig(ctx, &lambda.DeleteFunctionUrlConfigInput{FunctionName: &name, Qualifier: &alias})
	if apierror.IgnoreNotFound(err) != nil {
		return apierror.Wrap(err, "delete the URL of %s", alias)
	}
	_, err = f.client.DeleteAlias(ctx, &lambda.DeleteAliasInput{FunctionName: &name, Name: &alias})
	return apierror.Wrap(apierror.IgnoreNotFound(err), "delete the alias %s of %s", alias, name)
}
