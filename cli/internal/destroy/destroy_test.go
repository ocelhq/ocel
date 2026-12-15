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

var (
	here = provider.Repository{Name: "github.com/acme/shop", Directory: "."}
	shop = provider.ProjectID{Name: "shop", Environment: "production"}
)

func deployShop(t *testing.T, apps ...string) *fake.Provider {
	t.Helper()
	p := fake.New()
	for _, name := range apps {
		build := provider.Build{App: provider.AppID{Project: shop, Name: name}, Compute: provider.Serverless, Repository: here, Dir: buildoutputtest.Write(t, "hello")}
		if _, err := p.CreateRelease(t.Context(), build); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func options(p provider.Provider, confirm func(context.Context, provider.ProjectID, []resource.Resource) error) Options {
	return Options{Project: project.Project{ID: shop, Apps: []project.App{{ID: provider.AppID{Project: shop, Name: "web"}}}}, Provider: p, Repository: here, Confirm: confirm}
}

func confirmAlways(context.Context, provider.ProjectID, []resource.Resource) error { return nil }

func wantApps(t *testing.T, p provider.Provider, want int) {
	t.Helper()
	if found, err := p.FindProject(t.Context(), shop); err != nil || len(found.Apps) != want {
		t.Errorf("FindProject() = %+v, %v, want %d apps", found, err, want)
	}
}

func TestRun(t *testing.T) {
	t.Run("shows and takes every app of the project, even ones no longer in it", func(t *testing.T) {
		p := deployShop(t, "api", "web")
		err := Run(t.Context(), options(p, func(_ context.Context, id provider.ProjectID, resources []resource.Resource) error {
			wantApps(t, p, 2)
			if id != shop || len(resources) != 2 || resources[0].ID != "https://shop-production-api.example" {
				t.Errorf("asked about %s, %q", id, resources)
			}
			return nil
		}))
		if err != nil {
			t.Fatal(err)
		}
		wantApps(t, p, 0)
	})
	t.Run("nothing goes without confirmation", func(t *testing.T) {
		p, refusal := deployShop(t, "web"), errors.New("no")
		if err := Run(t.Context(), options(p, func(context.Context, provider.ProjectID, []resource.Resource) error { return refusal })); !errors.Is(err, refusal) {
			t.Errorf("err = %v", err)
		}
		wantApps(t, p, 1)
	})
	t.Run("a project from elsewhere is refused however it was named", func(t *testing.T) {
		for _, guessed := range []bool{true, false} {
			p := deployShop(t, "web")
			opts := options(p, confirmAlways)
			opts.Repository = provider.Repository{Name: "github.com/acme/shop", Directory: "apps/api"}
			opts.Project.NameIsGuessed = guessed
			var known *failure.Error
			if err := Run(t.Context(), opts); !errors.As(err, &known) || known.Code != failure.NameTaken {
				t.Errorf("err = %v, want code %s", err, failure.NameTaken)
			}
			wantApps(t, p, 1)
		}
	})
	t.Run("destroying nothing says so without asking", func(t *testing.T) {
		var warning string
		ctx := progress.WithObserver(t.Context(), func(e progress.Event) {
			if e.Kind == progress.Warned {
				warning = e.Text
			}
		})
		err := Run(ctx, options(fake.New(), func(context.Context, provider.ProjectID, []resource.Resource) error {
			t.Error("asked")
			return nil
		}))
		if err != nil || warning != `project "shop" isn't deployed` {
			t.Errorf("warned %q, err = %v", warning, err)
		}
	})
	t.Run("an interrupted destroy says what is left", func(t *testing.T) {
		for during, want := range map[string]string{
			`Looking up project "shop"`: "Nothing was destroyed.",
			`Destroying app "web"`:      "Run ocel destroy again to finish.",
		} {
			t.Run(during, func(t *testing.T) {
				ctx, cancel := context.WithCancelCause(t.Context())
				ctx = progress.WithObserver(ctx, func(e progress.Event) {
					if e.Text == during {
						cancel(interrupt.Err)
					}
				})
				var known *failure.Error
				err := Run(ctx, options(deployShop(t, "web"), func(ctx context.Context, _ provider.ProjectID, _ []resource.Resource) error { return ctx.Err() }))
				if !errors.As(err, &known) || known.Hint != want || !errors.Is(err, interrupt.Err) {
					t.Errorf("got %#v, want %q", err, want)
				}
			})
		}
	})
}
