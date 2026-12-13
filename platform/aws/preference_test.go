package aws

import (
	"context"
	"testing"

	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/platform/aws/account"
	"github.com/ocelhq/ocel/platform/aws/compute"
)

type deployedOrNot struct {
	compute.Functions
	exists bool
}

func (f deployedOrNot) FindRepository(context.Context, provider.AppID) (string, bool, error) {
	return "", f.exists, nil
}

func TestChooseKind(t *testing.T) {
	const withWebFunctions, without = "us-east-1", "eu-central-1"
	for name, tc := range map[string]struct {
		preference preference
		region     string
		deployedOn string
		want       string
		says       bool
	}{
		"a new app": {region: withWebFunctions, want: webKind},
		"a new app where web functions don't exist":  {region: without, want: eventKind, says: true},
		"an app stays on an event function":          {region: withWebFunctions, deployedOn: eventKind, want: eventKind},
		"an app moves when told to":                  {region: withWebFunctions, deployedOn: eventKind, preference: preferWeb, want: webKind},
		"an app moves back when told to":             {region: withWebFunctions, deployedOn: webKind, preference: preferEvent, want: eventKind},
		"web functions preferred, but not available": {region: without, preference: preferWeb, want: eventKind, says: true},
	} {
		t.Run(name, func(t *testing.T) {
			said := false
			ctx := progress.WithObserver(t.Context(), func(progress.Event) { said = true })
			p := &Provider{
				account:    account.Account{Region: tc.region},
				preference: tc.preference,
				functions: map[string]compute.Functions{
					webKind:   deployedOrNot{exists: tc.deployedOn == webKind},
					eventKind: deployedOrNot{exists: tc.deployedOn == eventKind},
				},
			}
			got, err := p.chooseKind(ctx, provider.AppID{Name: "web"})
			if err != nil || got != tc.want || said != tc.says {
				t.Errorf("got %s, %v, said %v; want %s, said %v", got, err, said, tc.want, tc.says)
			}
		})
	}
}

func TestReadPreferenceRefusesATypo(t *testing.T) {
	if _, err := readPreference("yes"); err == nil {
		t.Error("got nil, want an error")
	}
}
