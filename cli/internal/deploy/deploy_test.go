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

func appThat(name, responds string) project.App {
	builder := build.Builder(func(_ context.Context, in build.Input) (buildoutput.Output, error) {
		return buildoutput.Output{Function: buildoutput.Function{Handler: "index.js"}}, os.WriteFile(filepath.Join(in.FunctionDir, "index.js"), []byte(responds), 0o644)
	})
	return project.App{ID: provider.AppID{Project: shop, Name: name}, Compute: provider.Serverless, Builder: builder}
}

func TestADeployMakesEveryAppLive(t *testing.T) {
	d := newDeployment()
	if err := d.run(t, appThat("web", "web 1"), appThat("api", "api 1")); err != nil {
		t.Fatal(err)
	}
	if err := d.run(t, appThat("web", "web 2"), appThat("api", "api 2")); err != nil {
		t.Fatal(err)
	}
	d.wantLive(t, "web", "web 2")
	d.wantLive(t, "api", "api 2")
}

func TestAFailedReleaseLeavesEveryAppOnItsLiveRelease(t *testing.T) {
	d := newDeployment()
	if err := d.run(t, appThat("web", "web 1"), appThat("api", "api 1")); err != nil {
		t.Fatal(err)
	}
	if err := d.run(t, appThat("web", "web 2"), appThat("api", fake.BrokenHandler)); err == nil {
		t.Fatal("got nil, want an error")
	}
	d.wantLive(t, "web", "web 1")
	d.wantLive(t, "api", "api 1")
}

func TestAGuessedNameNeverReplacesAProjectFromElsewhere(t *testing.T) {
	for name, elsewhere := range map[string]provider.Repository{
		"another repository":                  {Name: "github.com/other/shop", Directory: "."},
		"another directory in the repository": {Name: "github.com/acme/shop", Directory: "apps/api"},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDeployment()
			if err := d.run(t, appThat("web", "theirs")); err != nil {
				t.Fatal(err)
			}

			d.repository = elsewhere
			var coded *failure.Error
			if err := d.run(t, appThat("web", "ours")); !errors.As(err, &coded) || coded.Code != failure.NameTaken {
				t.Fatalf("err = %v, want code %s", err, failure.NameTaken)
			}
			d.wantLive(t, "web", "theirs")

			d.guessed = false
			if err := d.run(t, appThat("web", "ours")); err != nil {
				t.Fatal(err)
			}
			d.wantLive(t, "web", "ours")
		})
	}
}

func TestAnInterruptedDeploySaysWhatIsLive(t *testing.T) {
	for during, want := range map[string]string{
		"Building app \"web\"":  "The new release didn't go live.",
		"Releasing app \"web\"": "The new release didn't go live.",
		"Promoting app \"web\"": "The new release of app \"web\" may be live already.",
		"Deleting old releases": "The new release of app \"web\" is live.",
	} {
		t.Run(during, func(t *testing.T) {
			ctx, cancel := context.WithCancelCause(t.Context())
			d := newDeployment()
			err := d.runIn(progress.WithObserver(ctx, func(e progress.Event) {
				if e.Text == during {
					cancel(interrupt.Err)
				}
			}), t, appThat("web", "web 1"))
			var known *failure.Error
			if !errors.As(err, &known) || known.Hint != want || !errors.Is(err, interrupt.Err) {
				t.Errorf("got %#v, want %q", err, want)
			}
		})
	}
}
