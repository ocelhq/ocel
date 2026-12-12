package project

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveNamesTheRootApp(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "package.json", `{"name": "@acme/web", "dependencies": {"next": "16"}}`)

	p, err := Resolve(ResolveOptions{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "acme-web" || len(p.Apps) != 1 || p.Apps[0].Name != "acme-web" || p.Apps[0].Dir != dir {
		t.Errorf("got project %q with apps %+v", p.Name, p.Apps)
	}
}

func TestResolveConfiguredApps(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "apps/web/package.json", `{"dependencies": {"next": "16"}}`)
	write(t, dir, "apps/api/package.json", `{"dependencies": {"hono": "4"}}`)
	write(t, dir, configFile, `{"apps": [
		{"path": "apps/web"},
		{"name": "backend", "path": "apps/api", "framework": "express", "entrypoint": "start.ts"}
	]}`)

	p, err := Resolve(ResolveOptions{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Apps) != 2 {
		t.Fatalf("got %d apps, want 2", len(p.Apps))
	}
	web, api := p.Apps[0], p.Apps[1]
	if web.Name != "web" || web.Framework.ID != "next" || web.Dir != filepath.Join(dir, "apps", "web") {
		t.Errorf("web = %+v", web)
	}
	if api.Name != "backend" || api.Framework.ID != "express" || api.Entrypoint != "start.ts" {
		t.Errorf("api = %+v", api)
	}
}

func TestResolveRejectsConfiguredApps(t *testing.T) {
	for name, tc := range map[string]struct{ apps, err string }{
		"outside the project": {`[{"path": "../web"}]`, "outside the project"},
		"missing directory":   {`[{"path": "apps/web"}]`, `app path "apps/web"`},
		"same name twice":     {`[{"name": "web"}, {"name": "web"}]`, `two apps are named "web"`},
		"unknown framework":   {`[{"framework": "nextjs"}]`, `unknown framework "nextjs"`},
		"unknown key":         {`[{"runtime": "node"}]`, "unknown field"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := nextApp(t)
			write(t, dir, configFile, `{"apps": `+tc.apps+`}`)
			if _, err := Resolve(ResolveOptions{Dir: dir}); err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Fatalf("err = %v, want one containing %q", err, tc.err)
			}
		})
	}
}
