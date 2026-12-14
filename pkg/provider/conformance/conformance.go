package conformance

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/pkg/resource"
)

type Subject struct {
	Context        context.Context
	Provider       provider.Provider
	App            provider.AppID
	Compute        provider.Compute
	BuildThat      func(t *testing.T, responds string) (dir string)
	BuildThatReads func(t *testing.T, variable string) (dir string)
	BrokenBuild    func(t *testing.T) (dir string)
	Get            func(t *testing.T, url string) (response string)
	Observe        progress.Observer
	Shared         []string
}

func Run(t *testing.T, s Subject) {
	repository := provider.Repository{Name: "github.com/acme/web", Directory: "apps/(web) + more"}
	reported := map[resource.Resource]bool{}
	observe := s.Observe
	s.Context = progress.WithObserver(s.Context, func(e progress.Event) {
		if observe != nil {
			observe(e)
		}
		switch e.Kind {
		case progress.Created:
			reported[e.Resource] = true
		case progress.Deleted:
			delete(reported, e.Resource)
		default:
			return
		}
		if !e.Resource.Valid() {
			t.Errorf("%q is not platform:service:Type and an id", e.Resource)
		}
	})

	create := func(t *testing.T, responds string) provider.Release {
		t.Helper()
		release, err := s.Provider.CreateRelease(s.Context, provider.Build{App: s.App, Compute: s.Compute, Repository: repository, Dir: s.BuildThat(t, responds)})
		if err != nil {
			t.Fatal(err)
		}
		return release
	}
	promote := func(t *testing.T, release provider.Release) string {
		t.Helper()
		url, err := s.Provider.Promote(s.Context, release)
		if err != nil {
			t.Fatal(err)
		}
		return url
	}
	wantResponse := func(t *testing.T, url, want string) {
		t.Helper()
		if got := s.Get(t, url); got != want {
			t.Errorf("%s answers %q, want %q", url, got, want)
		}
	}
	wantDeployed := func(t *testing.T, want bool) {
		t.Helper()
		got, err := s.Provider.FindProject(s.Context, s.App.Project)
		if err != nil {
			t.Fatal(err)
		}
		if !want {
			if len(got.Apps) != 0 {
				t.Errorf("FindProject() = %+v, want no apps", got)
			}
			return
		}
		if !slices.Equal(got.Apps, []provider.AppID{s.App}) || got.Repository != repository {
			t.Errorf("FindProject() = %+v, want %s from %s", got, s.App, repository)
		}
	}
	wantResources := func(t *testing.T, want bool) {
		t.Helper()
		got, err := s.Provider.ListResources(s.Context, s.App)
		if err != nil || (len(got) > 0) != want {
			t.Errorf("ListResources() = %q, %v, want some: %v", got, err, want)
		}
		for _, found := range got {
			if !found.Valid() {
				t.Errorf("%q is not platform:service:Type and an id", found)
			}
		}
		for created := range reported {
			if !slices.Contains(got, created) && !slices.Contains(s.Shared, created.Type) {
				t.Errorf("ListResources() = %q, want it to hold %q, which was reported as created", got, created)
			}
		}
	}

	var url string
	var first provider.Release
	steps := []struct {
		name string
		run  func(t *testing.T)
	}{
		{"a project that was never deployed has no apps", func(t *testing.T) {
			wantDeployed(t, false)
			wantResources(t, false)
		}},
		{"a compute it does not know is refused and creates nothing", func(t *testing.T) {
			_, err := s.Provider.CreateRelease(s.Context, provider.Build{App: s.App, Compute: "mainframe", Repository: repository, Dir: s.BuildThat(t, "one")})
			var refusal *failure.Error
			if !errors.As(err, &refusal) || refusal.Code != failure.ComputeUnsupported {
				t.Errorf("err = %v, want code %s", err, failure.ComputeUnsupported)
			}
			wantResources(t, false)
		}},
		{"the first release answers at the url once promoted", func(t *testing.T) {
			first = create(t, "one")
			url = promote(t, first)
			wantResponse(t, url, "one")
			wantDeployed(t, true)
			wantResources(t, true)
		}},
		{"a project whose name starts the same is another project", func(t *testing.T) {
			other := s.App.Project
			other.Name = other.Name[:len(other.Name)-1]
			if got, err := s.Provider.FindProject(s.Context, other); err != nil || len(got.Apps) != 0 {
				t.Errorf("FindProject(%s) = %+v, %v, want no apps", other, got, err)
			}
		}},
		{"a new release is not live until it is promoted", func(t *testing.T) {
			second := create(t, "two")
			wantResponse(t, url, "one")
			if got := promote(t, second); got != url {
				t.Errorf("the url moved from %s to %s", url, got)
			}
			wantResponse(t, url, "two")
		}},
		{"a build that does not start is refused and changes nothing", func(t *testing.T) {
			_, err := s.Provider.CreateRelease(s.Context, provider.Build{App: s.App, Compute: s.Compute, Repository: repository, Dir: s.BrokenBuild(t)})
			var refusal *failure.Error
			if !errors.As(err, &refusal) || refusal.Code != failure.AppUnhealthy {
				t.Fatalf("err = %v, want code %s", err, failure.AppUnhealthy)
			}
			t.Logf("%v\n%s", refusal, refusal.Output)
			wantResponse(t, url, "two")
		}},
		{"an older release can be promoted again", func(t *testing.T) {
			promote(t, first)
			wantResponse(t, url, "one")
		}},
		{"deleting old releases keeps the live one and the newest", func(t *testing.T) {
			third := create(t, "three")
			if err := s.Provider.DeleteOldReleases(s.Context, s.App, 1); err != nil {
				t.Fatal(err)
			}
			wantResponse(t, url, "one")
			promote(t, third)
			wantResponse(t, url, "three")
		}},
		{"a release keeps the variables it was created with", func(t *testing.T) {
			release := func(value string) provider.Release {
				created, err := s.Provider.CreateRelease(s.Context, provider.Build{
					App: s.App, Compute: s.Compute, Repository: repository, Dir: s.BuildThatReads(t, "GREETING"),
					Variables: map[string]string{"GREETING": value, "EMPTY": ""},
				})
				if err != nil {
					t.Fatal(err)
				}
				return created
			}
			const tricky = "it's \"$HOME\" & \\n\nthé end="
			older := release(tricky)
			promote(t, older)
			wantResponse(t, url, tricky)
			promote(t, release("changed"))
			wantResponse(t, url, "changed")
			promote(t, older)
			wantResponse(t, url, tricky)
		}},
		{"a destroyed app is gone from its project, and destroying it again is fine", func(t *testing.T) {
			for range 2 {
				if err := s.Provider.DestroyApp(s.Context, s.App); err != nil {
					t.Fatal(err)
				}
			}
			wantDeployed(t, false)
			wantResources(t, false)
		}},
	}
	for _, step := range steps {
		if !t.Run(step.name, step.run) {
			return
		}
	}
}
