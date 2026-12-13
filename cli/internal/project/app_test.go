package project

import (
	"errors"
	"strings"
	"testing"

	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/provider"
)

func TestResolveApp(t *testing.T) {
	for name, tc := range map[string]struct {
		config string
		want   App
	}{
		"name from package.json": {
			`{"provider": "aws"}`, App{Name: "acme-web", NameIsGuessed: true},
		},
		"name, framework and entrypoint from ocel.json": {
			`{"provider": "aws", "name": "Backend", "framework": "express", "entrypoint": "start.ts"}`,
			App{Name: "backend", Entrypoint: "start.ts"},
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
			if got.Name != tc.want.Name || got.NameIsGuessed != tc.want.NameIsGuessed || got.Entrypoint != tc.want.Entrypoint {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestIdentifyRejectsConfig(t *testing.T) {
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
}

func TestComputeIsChosenBeforeTheFramework(t *testing.T) {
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
}
