package aws_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"

	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/pkg/provider/conformance"
	"github.com/ocelhq/ocel/pkg/provider/fake"
	"github.com/ocelhq/ocel/pkg/provider/providerserver"
	aws "github.com/ocelhq/ocel/platform/aws/provider"
	"github.com/ocelhq/ocel/platform/aws/provider/control"
	"github.com/ocelhq/ocel/platform/aws/provider/edges"
)

func TestAWSProvider(t *testing.T) {
	conformance.RunWithoutAccount(t, conformance.Suite{
		Server:  providerserver.Config{Version: "test", New: aws.New},
		Options: provider.Options{"region": "us-east-1"},
		Binary:  buildProvider(t),
		Certificates: &conformance.CertificateChecks{
			Kind: edges.DefaultKind,
		},
	})
}

func TestAContainerBuiltFromAFunctionPassesTheConformanceSuite(t *testing.T) {
	t.Parallel()

	p := aws.NewProvider(control.Options{Region: "us-east-1"}, nil, awssdk.Config{Region: "us-east-1"}, defaultNamespace).PullingImagesWith(fake.PullStandInImage)
	conformance.RunFunctionContainers(t, p.Facts(), p.Runtime())
}

func TestTheRouterRegistryOpensTheRouterEveryEdgePairsWith(t *testing.T) {
	t.Parallel()

	p := aws.NewProvider(control.Options{Region: "us-east-1"}, nil, awssdk.Config{Region: "us-east-1"}, defaultNamespace)
	conformance.RunRouters(t, p.Facts(), p.Edges(), p.Routers())
}

func TestTheProviderNamesTheVendorAndSetsEveryHookItImplements(t *testing.T) {
	t.Parallel()

	p := aws.NewProvider(control.Options{Region: "us-east-1"}, nil, awssdk.Config{Region: "us-east-1"}, defaultNamespace)

	if p.Facts().Vendor != control.Vendor {
		t.Errorf("Facts().Vendor = %q, want %q", p.Facts().Vendor, control.Vendor)
	}
	for _, want := range []provider.BindingType{provider.BindingPostgres, provider.BindingBucket} {
		if !slices.Contains(p.Facts().Bindings, want) {
			t.Errorf("Facts().Bindings = %v, want it to include %s", p.Facts().Bindings, want)
		}
	}

	hooks := p.Hooks()
	for name, set := range map[string]bool{
		"Preflight":           hooks.Preflight != nil,
		"ProgramEdge":         hooks.ProgramEdge != nil,
		"EnsureImageRegistry": hooks.EnsureImageRegistry != nil,
		"OpenRegistryImages":  hooks.OpenRegistryImages != nil,
		"EnvSource":           hooks.EnvSource != nil,
		"BindingAccess":       hooks.BindingAccess != nil,
		"Inventory":           hooks.Inventory != nil,
		"Retirement":          hooks.Retirement != nil,
	} {
		if !set {
			t.Errorf("the aws provider's hooks leave %s nil, so the deploy skips a step this provider implements", name)
		}
	}
	if hooks.InfraPreflight != nil {
		t.Error("the aws provider's hooks set InfraPreflight, and no tier part it adds is one an infra stack needs: the deploy's preflight adds them, nags and ensures the runtime layers once")
	}
}

const prebuiltProviderEnv = "OCEL_AWS_PROVIDER_BINARY"

func buildProvider(t *testing.T) string {
	t.Helper()
	if prebuilt := os.Getenv(prebuiltProviderEnv); prebuilt != "" {
		return prebuilt
	}
	binary := filepath.Join(t.TempDir(), "deploy")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	build := exec.Command("go", "build", "-o", binary, "./cmd/deploy")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build the aws provider: %v\n%s", err, out)
	}
	return binary
}

func TestTopicsTasksAndWorkersAreServedRatherThanRefusedAtPreflight(t *testing.T) {
	t.Parallel()

	p := aws.NewProvider(control.Options{Region: "us-east-1"}, nil, awssdk.Config{Region: "us-east-1"}, defaultNamespace)
	conformance.RunWorkers(t, p.Facts())
}

func TestKVStoresAreServedRatherThanRefusedAtPreflight(t *testing.T) {
	t.Parallel()

	p := aws.NewProvider(control.Options{Region: "us-east-1"}, nil, awssdk.Config{Region: "us-east-1"}, defaultNamespace)
	conformance.RunKVStores(t, p.Facts())
}

func TestRealtimeIsServedRatherThanRefusedAtPreflight(t *testing.T) {
	t.Parallel()

	p := aws.NewProvider(control.Options{Region: "us-east-1"}, nil, awssdk.Config{Region: "us-east-1"}, defaultNamespace)
	if !slices.Contains(p.Facts().Bindings, provider.BindingRealtime) {
		t.Errorf("Facts().Bindings = %v, want realtime served over AppSync Events", p.Facts().Bindings)
	}
	conformance.RunRealtime(t, p.Facts())
}

func TestTheProviderOffersTheConsolesTrustAsABootstrapPart(t *testing.T) {
	t.Parallel()

	p := aws.NewProvider(control.Options{Region: "us-east-1"}, nil, awssdk.Config{Region: "us-east-1"}, defaultNamespace)
	boot, err := p.Bootstrap(edges.DefaultKind)
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	conformance.RunConsoleTrust(t, p.Facts(), boot.Parts())
}
