package deploy

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/ocelhq/ocel/cli/internal/build"
	"github.com/ocelhq/ocel/cli/internal/interrupt"
	"github.com/ocelhq/ocel/cli/internal/project"
	"github.com/ocelhq/ocel/pkg/buildoutput"
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/pkg/provider/fake"
)

var shop = provider.ProjectID{Name: "shop", Environment: "production"}

type deployment struct {
	provider   *fake.Provider
	repository provider.Repository
	guessed    bool
	urls       map[string]string
}

func newDeployment() *deployment {
	return &deployment{provider: fake.New(), repository: provider.Repository{Name: "github.com/acme/shop", Directory: "."}, guessed: true, urls: map[string]string{}}
}

func (d *deployment) run(t *testing.T, apps ...project.App) error {
	t.Helper()
	return d.runIn(t.Context(), t, apps...)
}

func (d *deployment) runIn(ctx context.Context, t *testing.T, apps ...project.App) error {
	t.Helper()
	result, err := Run(ctx, Options{
		Project:    project.Project{ID: shop, NameIsGuessed: d.guessed, Dir: t.TempDir(), Apps: apps},
		Provider:   d.provider,
		Repository: d.repository,
	})
	for _, app := range result.Apps {
		d.urls[app.Name] = app.URL
	}
	return err
}

func (d *deployment) wantLive(t *testing.T, app, want string) {
	t.Helper()
	if got, _ := d.provider.Get(d.urls[app]); got != want {
		t.Errorf("%s serves %q, want %q", app, got, want)
	}
}

func newApp(name, responds string) project.App {
	builder := build.Builder(func(_ context.Context, in build.Input) (buildoutput.Output, error) {
		return buildoutput.Output{Function: buildoutput.Function{Handler: "index.js"}}, os.WriteFile(filepath.Join(in.FunctionDir, "index.js"), []byte(responds), 0o644)
	})
	return project.App{ID: provider.AppID{Project: shop, Name: name}, Compute: provider.Serverless, Builder: builder}
}

func TestRun(t *testing.T) {
	t.Run("empty values stop the build and the error names only those variables in order", func(t *testing.T) {
		app := newApp("web", "")
		app.Framework.Variables = func(context.Context, string, string) (map[string]string, error) {
			return map[string]string{"ZZZ": "", "TOKEN": "private", "FOO": ""}, nil
		}
		app.Builder = func(context.Context, build.Input) (buildoutput.Output, error) {
			t.Fatal("the builder ran")
			return buildoutput.Output{}, nil
		}
		err := newDeployment().run(t, app)
		var refusal *failure.Error
		if !errors.As(err, &refusal) || refusal.Code != failure.VariablesRefused || refusal.Message != `app "web" has empty environment variables: FOO, ZZZ` {
			t.Fatalf("got %v, want a refusal naming only FOO and ZZZ", err)
		}
		if refusal.Hint == "" {
			t.Error("missing hint for empty variables")
		}
	})
	t.Run("a space, zero and false reach the app unchanged", func(t *testing.T) {
		d := newDeployment()
		app := newApp("web", "$SPACE/$ZERO/$FLAG")
		app.Framework.Variables = func(context.Context, string, string) (map[string]string, error) {
			return map[string]string{"SPACE": " ", "ZERO": "0", "FLAG": "false"}, nil
		}
		if err := d.run(t, app); err != nil {
			t.Fatal(err)
		}
		d.wantLive(t, "web", " /0/false")
	})
	t.Run("makes every app live", func(t *testing.T) {
		d := newDeployment()
		if err := d.run(t, newApp("web", "web 1"), newApp("api", "api 1")); err != nil {
			t.Fatal(err)
		}
		if err := d.run(t, newApp("web", "web 2"), newApp("api", "api 2")); err != nil {
			t.Fatal(err)
		}
		d.wantLive(t, "web", "web 2")
		d.wantLive(t, "api", "api 2")
	})
	t.Run("an app with domains is served on the first", func(t *testing.T) {
		d := newDeployment()
		web := newApp("web", "web 1")
		web.Domains = []string{"example.com", "www.example.com"}
		if err := d.run(t, web); err != nil {
			t.Fatal(err)
		}
		if got := d.urls["web"]; got != "https://example.com" {
			t.Errorf("the deploy printed %s, want https://example.com", got)
		}
		d.wantLive(t, "web", "web 1")
	})
	t.Run("a failed release leaves every app on its live release", func(t *testing.T) {
		d := newDeployment()
		if err := d.run(t, newApp("web", "web 1"), newApp("api", "api 1")); err != nil {
			t.Fatal(err)
		}
		if err := d.run(t, newApp("web", "web 2"), newApp("api", fake.BrokenHandler)); err == nil {
			t.Fatal("got nil, want an error")
		}
		d.wantLive(t, "web", "web 1")
		d.wantLive(t, "api", "api 1")
	})
	t.Run("a guessed name never replaces a project from elsewhere", func(t *testing.T) {
		for name, elsewhere := range map[string]provider.Repository{
			"another repository":                  {Name: "github.com/other/shop", Directory: "."},
			"another directory in the repository": {Name: "github.com/acme/shop", Directory: "apps/api"},
		} {
			t.Run(name, func(t *testing.T) {
				d := newDeployment()
				if err := d.run(t, newApp("web", "theirs")); err != nil {
					t.Fatal(err)
				}

				d.repository = elsewhere
				var coded *failure.Error
				if err := d.run(t, newApp("web", "ours")); !errors.As(err, &coded) || coded.Code != failure.NameTaken {
					t.Fatalf("err = %v, want code %s", err, failure.NameTaken)
				}
				d.wantLive(t, "web", "theirs")

				d.guessed = false
				if err := d.run(t, newApp("web", "ours")); err != nil {
					t.Fatal(err)
				}
				d.wantLive(t, "web", "ours")
			})
		}
	})
	t.Run("an interrupted deploy says what is live", func(t *testing.T) {
		for during, want := range map[string]string{
			"Building app \"web\"":    "The new release didn't go live.",
			"Releasing app \"web\"":   "The new release didn't go live.",
			"Promoting app \"web\"":   "The new release of app \"web\" may be live already.",
			"Cleaning up app \"web\"": "The new release of app \"web\" is live.",
		} {
			t.Run(during, func(t *testing.T) {
				ctx, cancel := context.WithCancelCause(t.Context())
				d := newDeployment()
				err := d.runIn(progress.WithObserver(ctx, func(e progress.Event) {
					if e.Text == during {
						cancel(interrupt.Err)
					}
				}), t, newApp("web", "web 1"))
				var known *failure.Error
				if !errors.As(err, &known) || known.Hint != want || !errors.Is(err, interrupt.Err) {
					t.Errorf("got %#v, want %q", err, want)
				}
			})
		}
	})
	t.Run("what cleaning up deletes is listed under its own step", func(t *testing.T) {
		var step *progress.Step
		ctx := progress.WithObserver(t.Context(), func(e progress.Event) {
			if e.Kind == progress.Deleted {
				step = e.Step
			}
		})
		_, err := Run(ctx, Options{
			Project:  project.Project{ID: shop, Dir: t.TempDir(), Apps: []project.App{newApp("web", "web 1")}},
			Provider: cleaningProvider{fake.New()},
		})
		if err != nil {
			t.Fatal(err)
		}
		if step == nil || step.Name != `Cleaning up app "web"` {
			t.Errorf("got step %+v", step)
		}
	})
}

type cleaningProvider struct{ *fake.Provider }

func (p cleaningProvider) DeleteOldReleases(ctx context.Context, app provider.AppID, keep int) error {
	progress.ReportDeleted(ctx, "aws:cloudfront:Distribution", "E1")
	return p.Provider.DeleteOldReleases(ctx, app, keep)
}
