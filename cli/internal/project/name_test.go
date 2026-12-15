package project

import (
	"errors"
	"strings"
	"testing"

	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/provider"
)

func productionProject(name string) provider.ProjectID {
	return provider.ProjectID{Name: name, Environment: "production"}
}

func TestProjectName(t *testing.T) {
	for name, tc := range map[string]struct {
		config string
		want   Project
	}{
		"name from package.json": {
			`{"provider": "aws"}`, Project{ID: productionProject("acme-web"), NameIsGuessed: true, Apps: []App{{}}},
		},
		"name, framework and entrypoint from ocel.json": {
			`{"provider": "aws", "name": "Backend", "framework": "express", "entrypoint": "start.ts"}`,
			Project{ID: productionProject("backend"), Apps: []App{{Entrypoint: "start.ts"}}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := expressApp(t)
			write(t, dir, "package.json", `{"name": "@acme/web", "dependencies": {"express": "5"}}`)
			write(t, dir, configFile, tc.config)
			p, err := Identify(Options{Dir: dir})
			if err != nil {
				t.Fatal(err)
			}
			if err := p.ChooseBuilders([]provider.Compute{provider.Serverless}); err != nil {
				t.Fatal(err)
			}
			got := p.Apps[0]
			if len(p.Apps) != 1 || got.Dir != dir || got.Framework.ID != "express" || got.Compute != provider.Serverless || got.Builder == nil {
				t.Errorf("got %+v", p.Apps)
			}
			if p.ID != tc.want.ID || got.ID != (provider.AppID{Project: p.ID, Name: p.ID.Name}) || p.NameIsGuessed != tc.want.NameIsGuessed || got.Entrypoint != tc.want.Apps[0].Entrypoint {
				t.Errorf("got %+v, want %+v", p, tc.want)
			}
		})
	}
}

func TestReadConfig(t *testing.T) {
	t.Run("rejects", func(t *testing.T) {
		for name, tc := range map[string]struct{ config, err string }{
			"unknown framework":       {`{"provider": "aws", "framework": "expressjs"}`, `unknown framework "expressjs"`},
			"unknown key":             {`{"provider": "aws", "runtime": "node"}`, "unknown field"},
			"a name without a letter": {`{"provider": "aws", "name": "--"}`, "no letters or digits"},
			"a provider in an array":  {`{"provider": ["aws"]}`, `"provider" must be a name`},
		} {
			t.Run(name, func(t *testing.T) {
				dir := expressApp(t)
				write(t, dir, configFile, tc.config)
				p, err := Identify(Options{Dir: dir})
				if err == nil {
					err = p.ChooseBuilders([]provider.Compute{provider.Serverless})
				}
				if err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("err = %v, want one containing %q", err, tc.err)
				}
			})
		}
	})
}

func TestProject_ChooseBuilders(t *testing.T) {
	t.Run("chooses compute before the framework", func(t *testing.T) {
		dir := t.TempDir()
		write(t, dir, "Dockerfile", "FROM scratch")
		for compute, want := range map[provider.Compute]failure.Code{
			provider.Serverless: failure.FrameworkNotFound,
			provider.Container:  failure.ComputeUnsupported,
		} {
			p, err := Identify(Options{Dir: dir})
			if err != nil {
				t.Fatal(err)
			}
			var known *failure.Error
			if err := p.ChooseBuilders([]provider.Compute{compute}); !errors.As(err, &known) || known.Code != want {
				t.Errorf("%s: err = %v, want code %s", compute, err, want)
			}
		}
	})
}
