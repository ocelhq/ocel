package framework

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ocelhq/ocel/cli/internal/source"
)

type files map[string]string

func writeFiles(t *testing.T, all files) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range all {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func detectIn(t *testing.T, all files, configured ID) (Detection, error) {
	t.Helper()
	dir, err := source.Read(writeFiles(t, all))
	if err != nil {
		return Detection{}, err
	}
	detection, err := Detect(dir, configured)
	if err != nil {
		return Detection{}, err
	}
	_, err = detection.ServerlessBuilder()
	return detection, err
}

func TestDetect(t *testing.T) {
	for name, tc := range map[string]struct {
		files    files
		id       ID
		evidence string
	}{
		"express": {
			files{"package.json": `{"dependencies": {"express": "5"}}`, "src/app.ts": `import express, { type Request } from "express"`},
			"express", "src/app.ts imports express",
		},
		"nest, though it uses express": {
			files{"package.json": `{"dependencies": {"@nestjs/core": "11", "express": "5"}}`, "src/main.ts": `import { NestFactory } from "@nestjs/core"`, "src/app.ts": `import "express"`},
			"nestjs", "src/main.ts imports @nestjs/core",
		},
		"express supersedes node": {
			files{"package.json": `{"dependencies": {"express": "5"}}`, "server.js": `const express = require('express')`},
			"express", "server.js imports express",
		},
		"express beside hono it never imports": {
			files{"package.json": `{"dependencies": {"express": "5", "hono": "4"}}`, "index.js": `import express from "express"`},
			"express", "index.js imports express",
		},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := detectIn(t, tc.files, "")
			if err != nil {
				t.Fatal(err)
			}
			if got.Framework.ID != tc.id || got.Evidence != tc.evidence {
				t.Errorf("got %s (%s), want %s (%s)", got.Framework.ID, got.Evidence, tc.id, tc.evidence)
			}
		})
	}
}

func TestDetectRefuses(t *testing.T) {
	const bothLibraries = `{"dependencies": {"express": "5", "hono": "4"}}`
	for name, tc := range map[string]struct {
		files files
		err   string
	}{
		"an empty directory":                 {files{}, "no framework detected"},
		"a package.json without an app":      {files{"package.json": `{}`, "index.js": ""}, "no framework detected"},
		"express no entrypoint imports":      {files{"package.json": `{"devDependencies": {"express": "5"}}`, "index.js": ""}, "no framework detected"},
		"a broken package.json":              {files{"package.json": `{`}, "package.json: "},
		"two server libraries":               {files{"package.json": bothLibraries, "app.js": `import "express"; import "hono"`}, "matches several frameworks: express (app.js imports express), hono (app.js imports hono)"},
		"two languages":                      {files{"package.json": `{"dependencies": {"next": "16"}}`, "go.mod": "", "main.go": ""}, "matches several frameworks: nextjs (package.json depends on next), go (has go.mod and has main.go)"},
		"next":                               {files{"package.json": `{"dependencies": {"next": "16"}}`}, "this is a Next.js app (package.json depends on next)"},
		"next from its config":               {files{"next.config.ts": ""}, "this is a Next.js app (has next.config.ts)"},
		"next with a custom express server":  {files{"package.json": `{"dependencies": {"next": "16", "express": "5"}}`, "server.js": `require("express")`}, "this is a Next.js app"},
		"next beside a stray pyproject.toml": {files{"package.json": `{"dependencies": {"next": "16"}}`, "pyproject.toml": ""}, "this is a Next.js app"},
		"sveltekit from devDependencies":     {files{"package.json": `{"devDependencies": {"@sveltejs/kit": "2"}}`}, "this is a SvelteKit app"},
		"plain node":                         {files{"server.js": ""}, "this is a Node.js app"},
		"python":                             {files{"requirements.txt": "", "src/main.py": ""}, "this is a Python app"},
		"rust":                               {files{"Cargo.toml": "", "src/main.rs": ""}, "this is a Rust app"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := detectIn(t, tc.files, ""); err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Fatalf("err = %v, want one containing %q", err, tc.err)
			}
		})
	}
}

func TestConfiguredFrameworkSkipsDetection(t *testing.T) {
	ambiguous := files{"package.json": `{"dependencies": {"next": "16"}}`, "go.mod": "", "main.go": ""}

	got, err := detectIn(t, ambiguous, "express")
	if err != nil || got.Framework.ID != "express" || got.Evidence != "set in ocel.json" {
		t.Errorf("got %s (%s), %v", got.Framework.ID, got.Evidence, err)
	}
	if _, err := detectIn(t, ambiguous, "go"); err == nil || !strings.Contains(err.Error(), "this is a Go app") {
		t.Errorf("err = %v, want go refused as unsupported", err)
	}
}

func TestRegistryIsConsistent(t *testing.T) {
	var ids []ID
	for _, f := range registry {
		if f.Name == "" || f.detect == nil || slices.Contains(ids, f.ID) {
			t.Errorf("framework %q needs a unique ID, a name and a detector", f.ID)
		}
		ids = append(ids, f.ID)
	}
	for _, f := range registry {
		for _, id := range f.supersedes {
			if !slices.Contains(ids, id) {
				t.Errorf("%s supersedes %q, which is not registered", f.ID, id)
			}
		}
	}
}
