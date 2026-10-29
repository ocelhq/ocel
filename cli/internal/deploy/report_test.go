package deploy

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/ocelhq/ocel/cli/internal/clitest"
	"github.com/ocelhq/ocel/cli/internal/deployreport"
	"github.com/ocelhq/ocel/cli/internal/jobcontext"
	"github.com/ocelhq/ocel/pkg/buildoutput"
	"github.com/ocelhq/ocel/pkg/environment"
	resourcesv1 "github.com/ocelhq/ocel/pkg/proto/app/resources/v1"
	costv1 "github.com/ocelhq/ocel/pkg/proto/common/cost/v1"
	consolev1 "github.com/ocelhq/ocel/pkg/proto/console/v1"
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/pkg/provider/fake"
	"github.com/ocelhq/ocel/pkg/router"
)

const fixtureTarget = "fake/box"

func reportingDeploy(t *testing.T) (Dependencies, clitest.FakeProject, *clitest.FakeConsole) {
	t.Helper()
	dependencies := newTestDependencies()
	stubBuild(&dependencies, apiFunction())
	fixture := setUpDeployProject(t)
	addAppToFixtureConfig(t, fixture.Root)
	writeHosting(t, fixture.Root, "api", "bld_api_1")
	fixture.Provider.FakeConnector().Runs(provider.ConnectorTarget{Fingerprint: fixtureTarget})
	console := clitest.ServeConsole(t)
	dependencies.Console = clitest.SignedInTo(console.URL)
	return dependencies, fixture, console
}

func deployOnce(t *testing.T, dependencies Dependencies, fixture clitest.FakeProject, opts deployOptions) (stdout, stderr string, err error) {
	t.Helper()
	var out, errOut bytes.Buffer
	clitest.AttachTerminalSink(dependencies.Invocation, &out)
	opts.yes = true
	err = runDeploy(context.Background(), dependencies, fixture.Root, opts, &out, &errOut, strings.NewReader(""))
	return out.String(), errOut.String(), err
}

func readDeployReport(t *testing.T, root string) *consolev1.Deployment {
	t.Helper()
	raw, err := os.ReadFile(deployreport.Path(root))
	if err != nil {
		t.Fatalf("read the deploy report: %v", err)
	}
	var report consolev1.Deployment
	if err := protojson.Unmarshal(raw, &report); err != nil {
		t.Fatalf("the deploy report is not a deployment's protojson: %v", err)
	}
	return &report
}

func TestADeployFromALinkedTreeReportsOneDeploymentToTheConsole(t *testing.T) {
	dependencies, fixture, console := reportingDeploy(t)
	console.Link(t, fixture.Root)

	stdout, stderr, err := deployOnce(t, dependencies, fixture, deployOptions{tag: "v9"})
	if err != nil {
		t.Fatalf("runDeploy err = %v; stdout=%s stderr=%s", err, stdout, stderr)
	}

	reports := console.Reports()
	if len(reports) != 1 {
		t.Fatalf("the console received %d reports, want 1; stderr=%s", len(reports), stderr)
	}
	got := reports[0].GetDeployment()
	if reports[0].GetProjectId() != clitest.FixtureConsoleProjectID {
		t.Errorf("project = %q, want the linked project", reports[0].GetProjectId())
	}
	if got.GetKind() != consolev1.DeploymentKind_DEPLOYMENT_KIND_DEPLOY || got.GetOutcome() != consolev1.DeploymentOutcome_DEPLOYMENT_OUTCOME_SUCCEEDED {
		t.Errorf("deployment is %v %v, want a succeeded deploy", got.GetKind(), got.GetOutcome())
	}
	if want := activePromotion(t, fixture, environment.TierProduction, router.DefaultPointer); want == "" || got.GetPromotion().GetId() != want || got.GetPromotion().GetTag() != "v9" {
		t.Errorf("promotion = %v, want the %q production now serves, tagged v9", got.GetPromotion(), want)
	}
	if got.GetTarget() != fixtureTarget || got.GetProvider().GetName() != "fake" {
		t.Errorf("target %q provider %q, want %q and fake", got.GetTarget(), got.GetProvider().GetName(), fixtureTarget)
	}
	if len(got.GetApps()) != 1 || got.GetApps()[0].GetName() != "api" || got.GetApps()[0].GetRelease() == "" {
		t.Errorf("apps = %v, want api at the release the provider made live", got.GetApps())
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want nothing from a report that went through", stderr)
	}
}

func TestADeployFromALinkedTreeReportsItsStartBeforeItsOutcome(t *testing.T) {
	dependencies, fixture, console := reportingDeploy(t)
	console.Link(t, fixture.Root)

	if _, stderr, err := deployOnce(t, dependencies, fixture, deployOptions{}); err != nil {
		t.Fatalf("runDeploy err = %v; stderr=%s", err, stderr)
	}

	starts, reports := console.Starts(), console.Reports()
	if len(starts) != 1 || len(reports) != 1 {
		t.Fatalf("the console received %d starts and %d reports, want one of each", len(starts), len(reports))
	}
	started := starts[0].GetDeployment()
	if started.GetId() != reports[0].GetDeployment().GetId() || started.GetKind() != consolev1.DeploymentKind_DEPLOYMENT_KIND_DEPLOY || started.GetTarget() != fixtureTarget || starts[0].GetProjectId() != clitest.FixtureConsoleProjectID {
		t.Fatalf("started %v, want the deploy the report names, of the linked project", starts[0])
	}
}

func TestADeployedPromotionIsSequencedByTheTimeTheRouterRecordedIt(t *testing.T) {
	dependencies, fixture, console := reportingDeploy(t)
	console.Link(t, fixture.Root)

	if _, stderr, err := deployOnce(t, dependencies, fixture, deployOptions{}); err != nil {
		t.Fatalf("runDeploy err = %v; stderr=%s", err, stderr)
	}

	active, _, err := fixture.Provider.Releases(environment.TierProduction, clitest.FixtureSlug).ReadActive(context.Background(), router.DefaultPointer)
	if err != nil {
		t.Fatal(err)
	}
	if got := console.Reports()[0].GetDeployment().GetPromotion().GetSeq(); got != active.Ts {
		t.Errorf("promotion seq = %d, want the router's ts %d", got, active.Ts)
	}
}

func TestTheDeployReportFileHoldsTheDocumentTheConsoleReceived(t *testing.T) {
	dependencies, fixture, console := reportingDeploy(t)
	console.Link(t, fixture.Root)

	if _, stderr, err := deployOnce(t, dependencies, fixture, deployOptions{}); err != nil {
		t.Fatalf("runDeploy err = %v; stderr=%s", err, stderr)
	}

	sent := console.Reports()[0].GetDeployment()
	if got := readDeployReport(t, fixture.Root); got.GetId() != sent.GetId() || got.GetPromotion().GetId() != sent.GetPromotion().GetId() || got.GetApps()[0].GetStorageCoordinate() == "" {
		t.Errorf("file holds %v, want the document the console received: %v", got, sent)
	}
}

func TestADeployFromAnUnlinkedTreeMakesNoCallAndPrintsOneHintNamingOcelLink(t *testing.T) {
	dependencies, fixture, console := reportingDeploy(t)

	_, stderr, err := deployOnce(t, dependencies, fixture, deployOptions{})
	if err != nil {
		t.Fatalf("runDeploy err = %v; stderr=%s", err, stderr)
	}

	if len(console.Reports()) != 0 {
		t.Errorf("the console received %d reports from an unlinked tree, want none", len(console.Reports()))
	}
	if lines := strings.Split(strings.TrimSpace(stderr), "\n"); len(lines) != 1 || !strings.Contains(lines[0], "`ocel link`") {
		t.Errorf("stderr = %q, want one hint line naming `ocel link`", stderr)
	}
	if got := readDeployReport(t, fixture.Root); got.GetOutcome() != consolev1.DeploymentOutcome_DEPLOYMENT_OUTCOME_SUCCEEDED {
		t.Errorf("the local report holds %v, want the deployment even when nothing is linked", got)
	}
}

func TestADeployWhoseConsoleIsUnreachableStillSucceedsWithOneWarningNamingTheDeployment(t *testing.T) {
	dependencies, fixture, _ := reportingDeploy(t)
	down := httptest.NewServer(http.NotFoundHandler())
	apiURL := down.URL
	down.Close()
	clitest.LinkToConsole(t, fixture.Root, apiURL)
	dependencies.Console = clitest.SignedInTo(apiURL)

	_, stderr, err := deployOnce(t, dependencies, fixture, deployOptions{})
	if err != nil {
		t.Fatalf("runDeploy err = %v, want a deploy to succeed whatever the console does; stderr=%s", err, stderr)
	}

	id := readDeployReport(t, fixture.Root).GetId()
	if lines := strings.Split(strings.TrimSpace(stderr), "\n"); len(lines) != 1 || !strings.Contains(lines[0], id) {
		t.Errorf("stderr = %q, want one warning line naming deployment %s", stderr, id)
	}
}

func TestAFailedDeployReportsAFailedDeploymentThatMadeNothingLive(t *testing.T) {
	dependencies, fixture, console := reportingDeploy(t)
	console.Link(t, fixture.Root)
	fixture.Provider.FakeStacks().Entering(func(provider.StackSpec) error { return errors.New("simulated deploy failure") })

	_, _, err := deployOnce(t, dependencies, fixture, deployOptions{})
	if err == nil {
		t.Fatal("runDeploy err = nil, want the simulated failure")
	}

	reports := console.Reports()
	if len(reports) != 1 {
		t.Fatalf("the console received %d reports, want the failed deployment", len(reports))
	}
	got := reports[0].GetDeployment()
	if got.GetOutcome() != consolev1.DeploymentOutcome_DEPLOYMENT_OUTCOME_FAILED || got.GetPromotion() != nil || !strings.Contains(got.GetError(), "simulated deploy failure") {
		t.Errorf("deployment = %v, want failed with the error and no promotion", got)
	}
}

func TestADeployWhoseReportCannotBeCompletedStillReportsItsLivePromotion(t *testing.T) {
	dependencies, fixture, console := reportingDeploy(t)
	console.Link(t, fixture.Root)
	corrupt := func() {
		clitest.WriteFile(t, filepath.Join(fixture.Root, buildoutput.StateDir, "output", "apps", "api", buildoutput.HostingFile), "{")
	}
	for _, kind := range []router.Kind{fake.RouterDirect, fake.RouterRelay} {
		fixture.Provider.Routers().(*fake.Routers).DataPlane(kind).BeforeNextPointerMove(corrupt)
	}

	_, _, err := deployOnce(t, dependencies, fixture, deployOptions{})

	live := activePromotion(t, fixture, environment.TierProduction, router.DefaultPointer)
	if err == nil || !strings.Contains(err.Error(), "deploy report") || !strings.Contains(err.Error(), live) {
		t.Errorf("runDeploy err = %v, want one saying promotion %s is live but its deploy report is incomplete", err, live)
	}
	reports := console.Reports()
	if len(reports) != 1 {
		t.Fatalf("the console received %d reports, want 1", len(reports))
	}
	if got := reports[0].GetDeployment(); got.GetOutcome() != consolev1.DeploymentOutcome_DEPLOYMENT_OUTCOME_SUCCEEDED || got.GetPromotion().GetId() != live {
		t.Errorf("deployment = %v, want succeeded with the live promotion %s", got, live)
	}
	if got := readDeployReport(t, fixture.Root); got.GetPromotion().GetId() != live {
		t.Errorf("the local report holds %v, want the live promotion", got)
	}
}

func TestADeploysSummaryCarriesTheDeploymentItWritesToTheReportFileWithNoConsoleToReportTo(t *testing.T) {
	dependencies, fixture, _ := reportingDeploy(t)
	dependencies.Console = deployreport.Console{}
	useJSONFormat(t, &dependencies)

	stream, stderr, err := deployOnce(t, dependencies, fixture, deployOptions{})
	if err != nil {
		t.Fatalf("runDeploy err = %v; stderr=%s", err, stderr)
	}

	evs := envelopes(t, stream)
	got := evs[len(evs)-1].GetSummary().GetDeploymentReport()
	file := readDeployReport(t, fixture.Root)
	if got.GetId() == "" || got.GetId() != file.GetId() || got.GetOutcome() != consolev1.DeploymentOutcome_DEPLOYMENT_OUTCOME_SUCCEEDED || got.GetPromotion().GetId() != file.GetPromotion().GetId() {
		t.Errorf("summary carries %v, want the deployment the report file holds: %v", got, file)
	}
	if got.GetTarget() != fixtureTarget || got.GetProvider().GetName() != "fake" {
		t.Errorf("target %q provider %q, want %q and fake", got.GetTarget(), got.GetProvider().GetName(), fixtureTarget)
	}
}

func TestAFailedDeploysSummaryCarriesTheFailedDeploymentItReports(t *testing.T) {
	dependencies, fixture, console := reportingDeploy(t)
	console.Link(t, fixture.Root)
	useJSONFormat(t, &dependencies)
	fixture.Provider.FakeStacks().Entering(func(provider.StackSpec) error { return errors.New("simulated deploy failure") })

	stream, _, err := deployOnce(t, dependencies, fixture, deployOptions{})
	if err == nil {
		t.Fatal("runDeploy err = nil, want the simulated failure")
	}

	evs := envelopes(t, stream)
	got := evs[len(evs)-1].GetSummary().GetDeploymentReport()
	if got.GetOutcome() != consolev1.DeploymentOutcome_DEPLOYMENT_OUTCOME_FAILED || !strings.Contains(got.GetError(), "simulated deploy failure") {
		t.Errorf("summary carries %v, want the failed deployment", got)
	}
	if reports := console.Reports(); len(reports) != 1 || reports[0].GetDeployment().GetId() != got.GetId() || reports[0].GetDeployment().GetError() != got.GetError() {
		t.Errorf("the console received %v, want the one deployment the summary carries", reports)
	}
}

func TestADryDeploysSummaryCarriesNoDeployment(t *testing.T) {
	dependencies, fixture, _ := reportingDeploy(t)
	useJSONFormat(t, &dependencies)

	stream, stderr, err := deployOnce(t, dependencies, fixture, deployOptions{dry: true})
	if err != nil {
		t.Fatalf("runDeploy err = %v; stderr=%s", err, stderr)
	}

	evs := envelopes(t, stream)
	if got := evs[len(evs)-1].GetSummary().GetDeploymentReport(); got != nil {
		t.Errorf("summary carries %v from a dry run, want none", got)
	}
}

func TestADryDeployReportsNothing(t *testing.T) {
	dependencies, fixture, console := reportingDeploy(t)
	console.Link(t, fixture.Root)

	if _, stderr, err := deployOnce(t, dependencies, fixture, deployOptions{dry: true}); err != nil {
		t.Fatalf("runDeploy err = %v; stderr=%s", err, stderr)
	}

	if len(console.Reports()) != 0 {
		t.Errorf("the console received %d reports from a dry run, want none: it made nothing live", len(console.Reports()))
	}
}

func TestAPreviewUpFromALinkedTreeReportsOnePreviewDeploymentToTheConsole(t *testing.T) {
	fixture := setUpPreviewProject(t)
	fixture.Provider.FakeConnector().Runs(provider.ConnectorTarget{Fingerprint: fixtureTarget})
	dependencies := previewDependencies("feature/login", "")
	console := clitest.ServeConsole(t)
	console.Link(t, fixture.Root)
	dependencies.Console = clitest.SignedInTo(console.URL)

	previewUp(t, fixture, dependencies, previewUpOptions{name: "release-v2"})

	reports := console.Reports()
	if len(reports) != 1 {
		t.Fatalf("the console received %d reports, want 1", len(reports))
	}
	got := reports[0].GetDeployment()
	if got.GetKind() != consolev1.DeploymentKind_DEPLOYMENT_KIND_PREVIEW_UP || got.GetOutcome() != consolev1.DeploymentOutcome_DEPLOYMENT_OUTCOME_SUCCEEDED {
		t.Errorf("deployment is %v %v, want a succeeded preview up", got.GetKind(), got.GetOutcome())
	}
	if got.GetEnvironment().GetIdentity() != "release-v2" || got.GetPromotion().GetId() == "" {
		t.Errorf("environment %v promotion %v, want preview release-v2 and the promotion it made live", got.GetEnvironment(), got.GetPromotion())
	}
	if file := readDeployReport(t, fixture.Root); file.GetId() != got.GetId() {
		t.Errorf("the report file holds deployment %q, want the %q the console received", file.GetId(), got.GetId())
	}
}

func removeWithConsole(t *testing.T, fixture clitest.FakeProject, dependencies Dependencies, opts previewRemoveOptions) (stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	clitest.AttachTerminalSink(dependencies.Invocation, &out)
	if err := runPreviewRemove(context.Background(), dependencies, fixture.Root, opts, &out, &errOut, strings.NewReader("")); err != nil {
		t.Fatalf("runPreviewRemove err = %v; stdout=%s stderr=%s", err, out.String(), errOut.String())
	}
	return errOut.String()
}

func TestRemovingAPreviewFromALinkedTreeRecordsOneEnvironmentEvent(t *testing.T) {
	fixture := setUpPreviewProject(t)
	dependencies := previewDependencies("feature/login", "")
	previewUp(t, fixture, dependencies, previewUpOptions{name: "release-v2"})
	console := clitest.ServeConsole(t)
	console.Link(t, fixture.Root)
	dependencies.Console = clitest.SignedInTo(console.URL)

	stderr := removeWithConsole(t, fixture, dependencies, previewRemoveOptions{name: "release-v2"})

	events := console.Events()
	if len(events) != 1 {
		t.Fatalf("the console received %d environment events, want 1; stderr=%s", len(events), stderr)
	}
	got := events[0].GetEvent()
	if got.GetKind() != consolev1.EnvironmentEventKind_ENVIRONMENT_EVENT_KIND_PREVIEW_REMOVED || got.GetEnvironment().GetIdentity() != "release-v2" {
		t.Errorf("event = %v, want release-v2 removed", got)
	}
	if events[0].GetProjectId() != clitest.FixtureConsoleProjectID || stderr != "" {
		t.Errorf("project %q stderr %q, want the linked project and no output", events[0].GetProjectId(), stderr)
	}
}

func TestRemovingAPreviewFromAnUnlinkedTreeMakesNoCallAndPrintsOneHintNamingOcelLink(t *testing.T) {
	fixture := setUpPreviewProject(t)
	dependencies := previewDependencies("feature/login", "")
	previewUp(t, fixture, dependencies, previewUpOptions{name: "release-v2"})
	console := clitest.ServeConsole(t)
	dependencies.Console = clitest.SignedInTo(console.URL)

	stderr := removeWithConsole(t, fixture, dependencies, previewRemoveOptions{name: "release-v2"})

	if len(console.Events()) != 0 {
		t.Errorf("the console received %d events from an unlinked tree, want none", len(console.Events()))
	}
	if lines := strings.Split(strings.TrimSpace(stderr), "\n"); len(lines) != 1 || !strings.Contains(lines[0], "`ocel link`") {
		t.Errorf("stderr = %q, want one hint line naming `ocel link`", stderr)
	}
}

func TestADeploysReportNamesTheVersionOfEachValueItsReleaseBakedIn(t *testing.T) {
	fixture := setUpVariablesProject(t, `[{"key":"LIVE_KEY","class":"VARIABLE_CLASS_SECRET","required":true},{"key":"BAKED_KEY","class":"VARIABLE_CLASS_PLAIN","required":true}]`)
	envSet(t, fixture, "LIVE_KEY", "sk_live_value", envOptions{})
	envSet(t, fixture, "BAKED_KEY", "first", envOptions{})
	envSet(t, fixture, "BAKED_KEY", "second", envOptions{})
	writeRootApp(t, fixture.Root)
	dependencies := newTestDependencies()
	stubBuild(&dependencies, nil)

	out, err := deployWith(t, dependencies, fixture, deployOptions{yes: true})
	if err != nil {
		t.Fatalf("runDeploy err = %v; out=%s", err, out)
	}

	apps := readDeployReport(t, fixture.Root).GetApps()
	if len(apps) != 1 {
		t.Fatalf("apps = %v, want the root app", apps)
	}
	values := apps[0].GetValues()
	if len(values) != 1 || values[0].GetKey() != "BAKED_KEY" || values[0].GetVersion() != 2 || values[0].GetEnvironment() != "" {
		t.Errorf("released values = %v, want BAKED_KEY at version 2 and no secret: a secret is read live", values)
	}
}

func TestADeploysReportNamesTheVariablesEachAppDeclares(t *testing.T) {
	fixture := setUpVariablesProject(t, `[{"key":"LIVE_KEY","class":"VARIABLE_CLASS_SECRET","required":true},{"key":"BAKED_KEY","class":"VARIABLE_CLASS_PLAIN","required":true}]`)
	envSet(t, fixture, "LIVE_KEY", "sk_live_value", envOptions{})
	envSet(t, fixture, "BAKED_KEY", "baked_value", envOptions{})
	writeRootApp(t, fixture.Root)
	dependencies := newTestDependencies()
	stubBuild(&dependencies, nil)

	out, err := deployWith(t, dependencies, fixture, deployOptions{yes: true})
	if err != nil {
		t.Fatalf("runDeploy err = %v; out=%s", err, out)
	}

	apps := readDeployReport(t, fixture.Root).GetApps()
	if len(apps) != 1 {
		t.Fatalf("apps = %v, want the root app", apps)
	}
	classes := map[string]resourcesv1.VariableClass{}
	for _, variable := range apps[0].GetVariables() {
		classes[variable.GetKey()] = variable.GetClass()
	}
	if classes["LIVE_KEY"] != resourcesv1.VariableClass_VARIABLE_CLASS_SECRET || classes["BAKED_KEY"] != resourcesv1.VariableClass_VARIABLE_CLASS_PLAIN {
		t.Errorf("declared variables = %v, want LIVE_KEY secret and BAKED_KEY plain", apps[0].GetVariables())
	}
}

func TestADeployRecordsWithItsReleaseTheDeclarationsGroupsAndValuesItsReportNames(t *testing.T) {
	t.Setenv("OCEL_TEST_ENV_GROUPS", `[{"key":"billing","required":true}]`)
	script := strings.Replace(clitest.EnvDeclarationScript, "{ definitions }", "{ definitions, groups: JSON.parse(process.env.OCEL_TEST_ENV_GROUPS!) }", 1)
	fixture := setUpVariablesProjectWith(t, `[{"key":"LIVE_KEY","class":"VARIABLE_CLASS_SECRET","group":"billing"},{"key":"BAKED_KEY","class":"VARIABLE_CLASS_PLAIN","required":true}]`, script)
	envSet(t, fixture, "LIVE_KEY", "sk_live_value", envOptions{})
	envSet(t, fixture, "BAKED_KEY", "baked_value", envOptions{})
	writeRootApp(t, fixture.Root)
	dependencies := newTestDependencies()
	stubBuild(&dependencies, nil)

	out, err := deployWith(t, dependencies, fixture, deployOptions{yes: true})
	if err != nil {
		t.Fatalf("runDeploy err = %v; out=%s", err, out)
	}

	report := readDeployReport(t, fixture.Root)
	if len(report.GetApps()) != 1 {
		t.Fatalf("apps = %v, want the root app", report.GetApps())
	}
	app := report.GetApps()[0]
	record, staged, err := fixture.Provider.Releases(environment.TierProduction, clitest.FixtureSlug).Record(context.Background(), app.GetName(), app.GetRelease())
	if err != nil || !staged {
		t.Fatalf("Record(%s, %s) = staged %v, err %v; want the record the deploy staged", app.GetName(), app.GetRelease(), staged, err)
	}

	if len(app.GetVariables()) != 2 || len(record.Declarations) != len(app.GetVariables()) {
		t.Fatalf("the record declares %d variables and the report %v, want the same two", len(record.Declarations), app.GetVariables())
	}
	for i, raw := range record.Declarations {
		var declared resourcesv1.VariableDefinition
		if err := protojson.Unmarshal(raw, &declared); err != nil {
			t.Fatal(err)
		}
		if !proto.Equal(&declared, app.GetVariables()[i]) {
			t.Errorf("declarations[%d] = %v, want the %v the report names: a rollback to this release reports what the record holds", i, &declared, app.GetVariables()[i])
		}
	}
	if len(report.GetVariableGroups()) != 1 || len(record.VariableGroups) != 1 {
		t.Fatalf("the record holds groups %s and the report %v, want billing in both", record.VariableGroups, report.GetVariableGroups())
	}
	var group resourcesv1.GroupDefinition
	if err := protojson.Unmarshal(record.VariableGroups[0], &group); err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(&group, report.GetVariableGroups()[0]) {
		t.Errorf("variableGroups[0] = %v, want the %v the report names", &group, report.GetVariableGroups()[0])
	}
	var recorded []*consolev1.ReleasedValue
	for _, value := range record.Values {
		recorded = append(recorded, &consolev1.ReleasedValue{Key: value.Key, Folder: value.Folder, Environment: value.Environment, Version: value.Version})
	}
	if len(app.GetValues()) != 1 || len(recorded) != 1 || !proto.Equal(recorded[0], app.GetValues()[0]) {
		t.Errorf("the record's values are %v, want exactly the %v the report names, and no version of the secret LIVE_KEY", recorded, app.GetValues())
	}
}

func TestALinkedDeployReportsAnEstimateOfItsMonthlyCost(t *testing.T) {
	dependencies, fixture, console := reportingDeploy(t)
	console.Link(t, fixture.Root)
	console.Prices.Answer(clitest.FakePriceCard(t))
	dependencies.Prices.CachePath = filepath.Join(t.TempDir(), "answers.json")

	_, stderr, err := deployOnce(t, dependencies, fixture, deployOptions{})
	if err != nil {
		t.Fatalf("runDeploy err = %v; stderr=%s", err, stderr)
	}

	estimate := console.Reports()[0].GetDeployment().GetEstimate()
	if estimate.GetProfile() != costv1.Profile_PROFILE_MODERATE || estimate.GetMonthlyUsage() != "1.00" {
		t.Errorf("estimate = %v, want the moderate profile pricing the api function at 1.00", estimate)
	}
	if got := readDeployReport(t, fixture.Root).GetEstimate(); got.GetMonthlyUsage() != estimate.GetMonthlyUsage() {
		t.Errorf("file estimate = %v, want the estimate the console received", got)
	}
	if calls := console.Prices.Calls(); len(calls) != 1 {
		t.Errorf("the deploy asked for prices %d times, want one lookup", len(calls))
	}
}

func TestADeployInAPipelineIsPricedByTheConsoleItReportsTo(t *testing.T) {
	dependencies, fixture, console := reportingDeploy(t)
	console.Prices.Answer(clitest.FakePriceCard(t))
	dependencies.Prices.CachePath = filepath.Join(t.TempDir(), "answers.json")
	tokenFile := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tokenFile, []byte("pipeline-token"), 0o600); err != nil {
		t.Fatal(err)
	}
	pipeline := &jobcontext.Context{ConsoleURL: console.URL, ProjectID: clitest.FixtureConsoleProjectID, Credential: jobcontext.JobToken{File: tokenFile}}
	dependencies.JobContext = pipeline
	dependencies.Console = deployreport.Console{Context: pipeline}

	_, stderr, err := deployOnce(t, dependencies, fixture, deployOptions{})
	if err != nil {
		t.Fatalf("runDeploy err = %v; stderr=%s", err, stderr)
	}

	if estimate := console.Reports()[0].GetDeployment().GetEstimate(); estimate.GetMonthlyUsage() != "1.00" {
		t.Errorf("estimate = %v, want the api function priced at 1.00 by the pipeline's console, with no link file and no saved login", estimate)
	}
	if sent := console.Prices.Authorization(); !slices.Equal(sent, []string{""}) {
		t.Errorf("price lookups carried %q, want one anonymous lookup: the pipeline's token is for reporting", sent)
	}
}

func TestADeployWhoseEstimateFailsReportsWithoutOneAndSaysNothing(t *testing.T) {
	dependencies, fixture, console := reportingDeploy(t)
	console.Link(t, fixture.Root)
	dependencies.Prices.CachePath = filepath.Join(t.TempDir(), "answers.json")

	stdout, stderr, err := deployOnce(t, dependencies, fixture, deployOptions{})
	if err != nil {
		t.Fatalf("runDeploy err = %v; stderr=%s", err, stderr)
	}

	if estimate := console.Reports()[0].GetDeployment().GetEstimate(); estimate != nil {
		t.Errorf("estimate = %v, want none from a console that prices nothing", estimate)
	}
	if said := strings.ToLower(stdout); stderr != "" || strings.Contains(said, "estimate_monthly_cost") || strings.Contains(said, "price") {
		t.Errorf("stdout=%q stderr=%q, want nothing said about the estimate", stdout, stderr)
	}
}
