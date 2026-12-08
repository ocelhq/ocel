package deploy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/ocelhq/ocel/cli/internal/build"
	"github.com/ocelhq/ocel/cli/internal/clierror"
	"github.com/ocelhq/ocel/cli/internal/commands"
	"github.com/ocelhq/ocel/cli/internal/declaration"
	"github.com/ocelhq/ocel/cli/internal/deployreport"
	"github.com/ocelhq/ocel/cli/internal/prerequisite"
	"github.com/ocelhq/ocel/cli/internal/project"
	"github.com/ocelhq/ocel/cli/internal/providerprocess"
	"github.com/ocelhq/ocel/cli/internal/run"
	"github.com/ocelhq/ocel/cli/internal/variableeditor"
	"github.com/ocelhq/ocel/cli/internal/variables"
	costv1 "github.com/ocelhq/ocel/pkg/proto/common/cost/v1"
	environmentv1 "github.com/ocelhq/ocel/pkg/proto/common/environment/v1"
	progressv1 "github.com/ocelhq/ocel/pkg/proto/common/progress/v1"
	consolev1 "github.com/ocelhq/ocel/pkg/proto/console/v1"
	runnerv1 "github.com/ocelhq/ocel/pkg/proto/runner/v1"
)

type Dependencies struct {
	commands.Invocation
	BuildApps               func(ctx context.Context, cfg *project.Project, variables map[string]build.AppVariables, archs map[string]string, workers build.HostedWorkers, host build.Host, log build.Log) (build.Output, error)
	RefuseUnbuildableImages func(ctx context.Context, span *run.Span, cfg *project.Project, archs map[string]string) error
	ReadPrebuilt            func(ctx context.Context, cfg *project.Project, archs map[string]string) (build.Output, error)
	BuildID                 func(projectDir, app string) (string, error)
	CollectDeclarations     func(ctx context.Context, cfg *project.Project, declarations *variables.Declarations, stdout, stderr io.Writer) ([]declaration.Resource, error)
	ServeVariableEditor     func(ctx context.Context, cfg *project.Project, provider *providerprocess.Provider, tier environmentv1.Tier, declarations *variables.Declarations, recovery *variableeditor.Recovery) (*variableeditor.Session, error)
	ReadGitBranch           func(ctx context.Context, dir string) (string, error)
	DiscoverPRNumber        func() string
}

type Options struct {
	Yes      bool
	Dry      bool
	Prebuilt bool
	NoWait   bool
	Remote   bool
}

func To(ctx context.Context, dependencies Dependencies, cwd string, target Target, opts Options, stdout, stderr io.Writer, stdin io.Reader) error {
	policy, resolved, err := ensureTarget(ctx, dependencies, target.command(), cwd, opts.Yes, opts.Dry, stdout, stdin)
	if prerequisite.IsDeclined(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if resolved.IsRemote(opts.Remote) {
		return toRemote(ctx, dependencies, cwd, resolved, target, opts, stdin)
	}
	if opts.NoWait {
		return commands.RefuseNoWait()
	}
	if opts.Yes && dependencies.Job() != nil {
		return &clierror.Error{Code: clierror.CodeUsage, Cause: fmt.Errorf("`%s` runs inside a job, where the console answers every confirmation, so --yes would consent for a person nobody asked: drop it", target.command())}
	}
	cfg := resolved.Project
	env, err := target.environment(ctx, dependencies, cwd)
	if err != nil {
		return err
	}

	if !opts.Dry {
		if err := deployreport.Clear(cfg.Dir); err != nil {
			return err
		}
	}

	deployTelemetry := watchDeploy(dependencies.Events, cfg, target.telemetryTarget(), opts.Dry)
	var report *consolev1.Deployment
	var starting sync.WaitGroup
	err = dependencies.WithProvider(ctx, cfg, target.command(), commands.OpenOptions{Intent: commands.Deploy, Tier: target.tier, Policy: policy, DryRun: policy.DryRun, ConsoleCredential: true}, func(ctx context.Context, p commands.ProviderRun) (err error) {
		run, check, provider := p.Run, p.Check, p.Provider
		var attempt *deployreport.Attempt
		var apps []*consolev1.App
		var succeeded *consolev1.Deployment
		var estimate *deployEstimate
		var estimated *costv1.Estimate
		defer func() {
			report = attempt.Report(time.Now(), apps, succeeded, err)
			if report != nil {
				report.Estimate = estimated
			}
			if succeeded != nil && report.GetEstimate() != nil {
				_ = deployreport.Write(attempt.Project.Dir, report)
			}
			run.SetDeploymentReport(report)
		}()
		facts, err := runPreflight(ctx, dependencies, policy, check, provider, p.Project, p.Preflight, opts.Prebuilt, env)
		if err == nil && !facts.declined && !opts.Dry {
			attempt = p.NewAttempt(ctx, check, target.kind(), facts.project, env, dependencies.DiscoverPRNumber())
			start := attempt.Start()
			starting.Go(func() { dependencies.Console.StartDeployment(ctx, cfg.Dir, start) })
		}
		check.End(err)
		if err != nil {
			return err
		}
		if facts.declined {
			run.Succeed("Nothing deployed to " + place(env))
			return nil
		}
		cfg := facts.project
		infra := newInfraProvisioning(provider, env, facts)
		defer func() { err = errors.Join(err, infra.release(ctx, run, cfg.Slug)) }()
		defer run.BeforeForcedStop(func() { infra.abandonBeforeForcedStop(ctx, cfg.Slug) })()

		d := newDeployRun(dependencies, target, cfg, provider, env, facts, infra, policy, opts, dependencies.IsBrowserReachable(stdin))
		phase := run.Phase(progressv1.Phase_PHASE_BUILD)
		releaseOutput, err := build.LockOutput(ctx, phase, cfg)
		if err != nil {
			phase.End(err)
			return err
		}
		defer releaseOutput()
		defer func() { estimated = estimate.finish(succeeded != nil) }()
		manifest, inline, err := d.buildManifest(ctx, phase)
		phase.End(err)
		if prerequisite.IsDeclined(err) {
			run.Succeed(err.Error())
			return nil
		}
		if err != nil {
			return err
		}
		deployTelemetry.noteManifest(manifest)
		if manifest == nil {
			run.Succeed(nothingToDeploy(cfg))
			return nil
		}
		apps, _ = d.appsDeployed(manifest, nil)
		if attempt != nil {
			attempt.VariableGroups = d.variableGroups()
		}

		req, err := d.request(manifest, inline)
		if err != nil {
			return err
		}

		if opts.Dry {
			return showDeployPlan(ctx, run, provider, req, "Proposed changes to "+place(env), cfg.Slug, place(env), describePlannedPreBuild(d.preBuild, opts.Prebuilt))
		}

		if attempt != nil {
			estimate = startEstimate(ctx, dependencies, phase, provider, cfg, manifest, env)
		}
		infra.stopRenewing()
		out, err := streamDeploy(ctx, provider, req)
		var unread error
		apps, unread = d.appsDeployed(manifest, out.apps)
		if err != nil {
			return err
		}
		infra.markShipped()
		deployTelemetry.noteDeployed()

		if succeeded, err = deployreport.WriteSucceeded(attempt, apps, out.promotion(target.tag), unread); err != nil {
			return err
		}
		run.Succeed(fmt.Sprintf("Deployed %s to %s", cfg.Slug, place(env)))
		return nil
	})
	deployTelemetry.record(dependencies.RecordEvent, err)
	starting.Wait()
	dependencies.Console.ReportDeployment(ctx, cfg.Dir, report, stderr)
	return err
}

func toRemote(ctx context.Context, dependencies Dependencies, cwd string, resolved commands.Target, target Target, opts Options, stdin io.Reader) error {
	switch {
	case opts.Dry:
		return commands.RefuseRemote(target.command() + " --dry")
	case opts.Prebuilt:
		return commands.RefuseRemote(target.command() + " --prebuilt")
	}
	remote := commands.RemoteRun{Command: target.command(), Tiers: []environmentv1.Tier{target.tier}, Kind: runnerv1.JobCommand_JOB_COMMAND_DEPLOY, Tag: target.tag, NoWait: opts.NoWait, Yes: opts.Yes}
	if target.isPreview() {
		env, err := target.environment(ctx, dependencies, cwd)
		if err != nil {
			return err
		}
		remote.Kind = runnerv1.JobCommand_JOB_COMMAND_PREVIEW_UP
		remote.Preview = &runnerv1.PreviewTarget{Name: env.GetIdentity(), Label: env.GetLabel(), Persistent: target.persistent}
	}
	return dependencies.RunRemote(ctx, resolved, stdin, remote)
}
