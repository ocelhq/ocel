package cost

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/ocelhq/ocel/pkg/pricing"
	costv1 "github.com/ocelhq/ocel/pkg/proto/common/cost/v1"
)

func TestARenderedScanShowsEveryResourceOnceWhateverItsScopesClaim(t *testing.T) {
	set := &costv1.ResourceSet{
		Scopes: []*costv1.Scope{
			{Id: "app", Kind: "app", Name: "web"},
			{Id: "app", Parent: "app", Kind: "app", Name: "web again"},
			{Id: "", Kind: "unnamed"},
			{Id: "left", Parent: "right", Kind: "app", Name: "left"},
			{Id: "right", Parent: "left", Kind: "app", Name: "right"},
		},
		Resources: []*costv1.Resource{
			{Id: "fn", Scope: "app", Type: "fake_function", Name: "in-app"},
			{Id: "loose", Type: "fake_function", Name: "at-root"},
			{Id: "l", Scope: "left", Type: "fake_function", Name: "in-left"},
			{Id: "r", Scope: "right", Type: "fake_function", Name: "in-right"},
		},
	}
	estimates := byProfile{pricing.DefaultProfile: &costv1.Estimate{Currency: "USD"}}

	var out bytes.Buffer
	if err := render(&out, "scan", set, estimates, pricing.DefaultProfile, nil); err != nil {
		t.Fatalf("render() = %v", err)
	}

	for _, name := range []string{"in-app", "at-root", "in-left", "in-right"} {
		if n := strings.Count(out.String(), name); n != 1 {
			t.Errorf("%s shown %d times, want once:\n%s", name, n, out.String())
		}
	}
}

func TestARenderedDiffShowsAChangeItCannotPriceAsUnknown(t *testing.T) {
	set := &costv1.ResourceSet{Resources: []*costv1.Resource{{Id: "svc", Type: "aws_ecs_service"}}}
	diffs := map[costv1.Profile]*costv1.EstimateDiff{}
	for _, each := range pricing.Profiles() {
		diffs[each] = &costv1.EstimateDiff{
			Current: &costv1.Estimate{Currency: "USD"}, Proposed: &costv1.Estimate{Currency: "USD"},
			MonthlyFixedDelta: "0.00", MonthlyUsageDelta: "0.00",
			Resources: []*costv1.ResourceChange{{Resource: "svc", Change: costv1.ResourceChange_CHANGE_MODIFIED, MonthlyUsageDelta: "0.00"}},
		}
	}

	var out bytes.Buffer
	if err := renderDiff(&out, "diff", set, set, diffs, pricing.DefaultProfile, nil); err != nil {
		t.Fatalf("renderDiff() = %v", err)
	}

	row := strings.Fields(strings.Split(out.String(), "\n")[3])
	if want := []string{"svc", "aws_ecs_service", "changed", "unknown", "+0.00"}; !slices.Equal(row, want) {
		t.Errorf("row = %v, want %v:\n%s", row, want, out.String())
	}
}

func estimated(id string, components ...*costv1.CostComponent) *costv1.ResourceEstimate {
	return &costv1.ResourceEstimate{Resource: id, Status: costv1.ResourceEstimate_STATUS_NO_PRICE, Components: components}
}

func missing(name, detail string) *costv1.CostComponent {
	return &costv1.CostComponent{Name: name, PriceStatus: costv1.CostComponent_PRICE_STATUS_MISSING, PriceDetail: detail}
}

func renderedDiff(t *testing.T, set *costv1.ResourceSet, current, proposed *costv1.Estimate) string {
	t.Helper()
	current.Currency, proposed.Currency = "USD", "USD"
	diffs := map[costv1.Profile]*costv1.EstimateDiff{}
	for _, each := range pricing.Profiles() {
		diffs[each] = pricing.Diff(set, set, current, proposed)
	}
	var out bytes.Buffer
	if err := renderDiff(&out, "diff", set, set, diffs, pricing.DefaultProfile, nil); err != nil {
		t.Fatalf("renderDiff() = %v", err)
	}
	return out.String()
}

func TestARenderedDiffSaysWhyEachSideHasNoPrice(t *testing.T) {
	set := &costv1.ResourceSet{Resources: []*costv1.Resource{
		{Id: "found", Type: "aws_lb"}, {Id: "lost", Type: "aws_lb"}, {Id: "foreign", Type: "aws_thing"},
	}}
	priced := &costv1.CostComponent{Name: "Hours", PriceStatus: costv1.CostComponent_PRICE_STATUS_PRICED, MonthlyCost: "5.00"}
	pricedAt := func(id string) *costv1.ResourceEstimate {
		return &costv1.ResourceEstimate{Resource: id, Status: costv1.ResourceEstimate_STATUS_PRICED, MonthlyFixed: "5.00", MonthlyUsage: "0.00", Components: []*costv1.CostComponent{priced}}
	}

	out := renderedDiff(t, set,
		&costv1.Estimate{Resources: []*costv1.ResourceEstimate{estimated("found", missing("Hours", "was network")), pricedAt("lost"),
			{Resource: "foreign", Status: costv1.ResourceEstimate_STATUS_UNSUPPORTED}}},
		&costv1.Estimate{Resources: []*costv1.ResourceEstimate{pricedAt("found"), estimated("lost", missing("Hours", "is network")), pricedAt("foreign")}})

	for _, want := range []string{
		"! current Hours: no price, was network\n",
		"! proposed Hours: no price, is network\n",
		"! current: unsupported\n",
	} {
		if strings.Count(out, want) != 1 {
			t.Errorf("the diff does not say %q once:\n%s", want, out)
		}
	}
}

func TestARenderedDiffNamesAResourceUnpricedOnBothSides(t *testing.T) {
	set := &costv1.ResourceSet{Resources: []*costv1.Resource{
		{Id: "table", Type: "aws_dynamodb_table"}, {Id: "balancer", Type: "aws_lb"}, {Id: "one", Type: "aws_thing"}, {Id: "two", Type: "aws_thing"},
	}}
	unsupported := func(id string) *costv1.ResourceEstimate {
		return &costv1.ResourceEstimate{Resource: id, Status: costv1.ResourceEstimate_STATUS_UNSUPPORTED}
	}

	out := renderedDiff(t, set,
		&costv1.Estimate{Resources: []*costv1.ResourceEstimate{estimated("table", missing("Capacity", "reserved")), estimated("balancer", missing("Hours", "was network")), unsupported("one"), unsupported("two")}},
		&costv1.Estimate{Resources: []*costv1.ResourceEstimate{estimated("table", missing("Capacity", "reserved")), estimated("balancer", missing("Hours", "is gateway")), unsupported("one"), unsupported("two")}})

	for _, want := range []string{
		"No priced resource changes its monthly cost.\n",
		"! current and proposed Capacity: no price, reserved\n",
		"! current Hours: no price, was network\n",
		"! proposed Hours: no price, is gateway\n",
		"  aws_thing ×2\n",
	} {
		if strings.Count(out, want) != 1 {
			t.Errorf("the diff does not say %q once:\n%s", want, out)
		}
	}
	for _, id := range []string{"table", "balancer"} {
		if strings.Count(out, id+" ") != 1 {
			t.Errorf("the diff does not name %s once:\n%s", id, out)
		}
	}
}

func TestARenderedDiffWithEveryPriceSaysNoResourceChanges(t *testing.T) {
	set := &costv1.ResourceSet{Resources: []*costv1.Resource{{Id: "vpc", Type: "aws_vpc"}}}
	free := func() *costv1.Estimate {
		return &costv1.Estimate{Resources: []*costv1.ResourceEstimate{{Resource: "vpc", Status: costv1.ResourceEstimate_STATUS_FREE}}}
	}

	out := renderedDiff(t, set, free(), free())

	if !strings.Contains(out, "No resource changes its monthly cost.\n") || strings.Contains(out, "!") {
		t.Errorf("the diff does not say nothing changes:\n%s", out)
	}
}
