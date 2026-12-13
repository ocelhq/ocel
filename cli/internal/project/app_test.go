package project

import (
	"strings"
	"testing"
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
			p, err := Resolve(ResolveOptions{Dir: dir})
			if err != nil {
				t.Fatal(err)
			}
			got := p.Apps[0]
			if len(p.Apps) != 1 || got.Dir != dir || got.Framework.ID != "express" {
				t.Errorf("got %+v", p.Apps)
			}
			if got.Name != tc.want.Name || got.NameIsGuessed != tc.want.NameIsGuessed || got.Entrypoint != tc.want.Entrypoint {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestResolveRejectsConfig(t *testing.T) {
	for name, tc := range map[string]struct{ config, err string }{
		"unknown framework":        {`{"provider": "aws", "framework": "expressjs"}`, `unknown framework "expressjs"`},
		"unknown key":              {`{"provider": "aws", "runtime": "node"}`, "unknown field"},
		"a name without a letter":  {`{"provider": "aws", "name": "--"}`, "no letters or digits"},
		"a provider in an array":   {`{"provider": ["aws"]}`, `"provider" must be a name`},
		"a provider not supported": {`{"provider": "gcp"}`, `unknown provider "gcp"`},
	} {
		t.Run(name, func(t *testing.T) {
			dir := expressApp(t)
			write(t, dir, configFile, tc.config)
			if _, err := Resolve(ResolveOptions{Dir: dir}); err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Fatalf("err = %v, want one containing %q", err, tc.err)
			}
		})
	}
}
