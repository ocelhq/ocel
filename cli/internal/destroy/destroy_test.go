package destroy

import (
	"context"
	"errors"
	"testing"

	"github.com/ocelhq/ocel/cli/internal/interrupt"
	"github.com/ocelhq/ocel/cli/internal/project"
	"github.com/ocelhq/ocel/pkg/buildoutput/buildoutputtest"
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/pkg/provider/fake"
	"github.com/ocelhq/ocel/pkg/resource"
)

const here = "github.com/acme/web"

var web = project.App{Name: "web"}

func providerWithWeb(t *testing.T) *fake.Provider {
	t.Helper()
	p := fake.New()
	if _, err := p.CreateRelease(t.Context(), provider.Build{App: web.ID(), Compute: provider.Serverless, Repository: here, Dir: buildoutputtest.Write(t, "hello")}); err != nil {
		t.Fatal(err)
	}
	return p
}

func options(p provider.Provider, confirm func(context.Context, string, []resource.Resource) error) Options {
	return Options{Project: project.Project{Apps: []project.App{web}}, Provider: p, Repository: here, Confirm: confirm}
}

func agree(context.Context, string, []resource.Resource) error { return nil }

func wantExists(t *testing.T, p provider.Provider, want bool) {
	t.Helper()
	if _, exists, err := p.FindRepository(t.Context(), web.ID()); err != nil || exists != want {
		t.Errorf("exists = %v, %v, want %v", exists, err, want)
	}
}

func TestDestroyShowsWhatGoesBeforeItGoes(t *testing.T) {
	p := providerWithWeb(t)
	err := Run(t.Context(), options(p, func(_ context.Context, app string, resources []resource.Resource) error {
		wantExists(t, p, true)
		if app != "web" || len(resources) != 1 || resources[0].ID != "https://web-production.example" {
			t.Errorf("asked about %s, %q", app, resources)
		}
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	wantExists(t, p, false)
}

func TestNothingGoesWithoutConfirmation(t *testing.T) {
	p, refusal := providerWithWeb(t), errors.New("no")
	if err := Run(t.Context(), options(p, func(context.Context, string, []resource.Resource) error { return refusal })); !errors.Is(err, refusal) {
		t.Errorf("err = %v", err)
	}
	wantExists(t, p, true)
}

func TestAnotherRepositorysAppIsRefusedHoweverItWasNamed(t *testing.T) {
	for _, guessed := range []bool{true, false} {
		p := providerWithWeb(t)
		opts := options(p, agree)
		opts.Repository = "github.com/other/web"
		opts.Project.Apps = []project.App{{Name: "web", NameIsGuessed: guessed}}
		var known *failure.Error
		if err := Run(t.Context(), opts); !errors.As(err, &known) || known.Code != failure.NameTaken {
			t.Errorf("err = %v, want code %s", err, failure.NameTaken)
		}
		wantExists(t, p, true)
	}
}

func TestDestroyingNothingSaysSoWithoutAsking(t *testing.T) {
	var warning string
	ctx := progress.WithObserver(t.Context(), func(e progress.Event) {
		if e.Kind == progress.Warned {
			warning = e.Text
		}
	})
	err := Run(ctx, options(fake.New(), func(context.Context, string, []resource.Resource) error {
		t.Error("asked")
		return nil
	}))
	if err != nil || warning != "nothing to destroy" {
		t.Errorf("warned %q, err = %v", warning, err)
	}
}

func TestAnInterruptedDestroySaysWhatIsLeft(t *testing.T) {
	for during, want := range map[string]string{
		"Looking up web": "Nothing was destroyed.",
		"Destroying web": "Run ocel destroy again to finish.",
	} {
		t.Run(during, func(t *testing.T) {
			ctx, cancel := context.WithCancelCause(t.Context())
			ctx = progress.WithObserver(ctx, func(e progress.Event) {
				if e.Text == during {
					cancel(interrupt.Err)
				}
			})
			var known *failure.Error
			err := Run(ctx, options(providerWithWeb(t), func(ctx context.Context, _ string, _ []resource.Resource) error { return ctx.Err() }))
			if !errors.As(err, &known) || known.Hint != want || !errors.Is(err, interrupt.Err) {
				t.Errorf("got %#v, want %q", err, want)
			}
		})
	}
}
