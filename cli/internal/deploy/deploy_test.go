package deploy

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/ocelhq/ocel/cli/internal/build"
	"github.com/ocelhq/ocel/cli/internal/clierror"
	"github.com/ocelhq/ocel/cli/internal/framework"
	"github.com/ocelhq/ocel/cli/internal/project"
	"github.com/ocelhq/ocel/pkg/buildoutput"
	"github.com/ocelhq/ocel/pkg/provider/fake"
)

type deployment struct {
	provider   *fake.Provider
	repository string
	urls       map[string]string
}

func newDeployment() *deployment {
	return &deployment{provider: fake.New(), repository: "github.com/acme/web", urls: map[string]string{}}
}

func (d *deployment) run(t *testing.T, apps ...project.App) error {
	t.Helper()
	return Run(t.Context(), Options{
		Project:    project.Project{Dir: t.TempDir(), Apps: apps},
		Provider:   d.provider,
		Repository: d.repository,
		Log:        io.Discard,
		OnLive:     func(app, url string) { d.urls[app] = url },
	})
}

func (d *deployment) wantLive(t *testing.T, app, want string) {
	t.Helper()
	if got, _ := d.provider.Get(d.urls[app]); got != want {
		t.Errorf("%s serves %q, want %q", app, got, want)
	}
}

func appThat(name, responds string) project.App {
	builder := build.Builder(func(_ context.Context, in build.Input) (buildoutput.Function, error) {
		return buildoutput.Function{Handler: "index.js"}, os.WriteFile(filepath.Join(in.FunctionDir, "index.js"), []byte(responds), 0o644)
	})
	return project.App{Name: name, NameIsGuessed: true, Framework: framework.Framework{Builder: builder}}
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

func TestAGuessedNameNeverReplacesAnotherRepositorysApp(t *testing.T) {
	d := newDeployment()
	if err := d.run(t, appThat("web", "theirs")); err != nil {
		t.Fatal(err)
	}

	d.repository = "github.com/other/web"
	ours := appThat("web", "ours")
	var coded *clierror.Error
	if err := d.run(t, ours); !errors.As(err, &coded) || coded.Code != clierror.NameTaken {
		t.Fatalf("err = %v, want code %s", err, clierror.NameTaken)
	}
	d.wantLive(t, "web", "theirs")

	ours.NameIsGuessed = false
	if err := d.run(t, ours); err != nil {
		t.Fatal(err)
	}
	d.wantLive(t, "web", "ours")
}
