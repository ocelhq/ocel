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
	t.Run("finds each framework and its evidence", func(t *testing.T) {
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
			"two server libraries": {
				files{"package.json": `{"dependencies": {"express": "5", "hono": "4"}}`, "app.js": `import "express"; import "hono"`},
				"express", "app.js imports express",
			},
			"hono": {
				files{"package.json": `{"dependencies": {"hono": "4"}}`, "src/index.ts": `import { Hono } from "hono"`},
				"hono", "src/index.ts imports hono",
			},
			"fastify": {
				files{"package.json": `{"dependencies": {"fastify": "5"}}`, "server.js": `import Fastify from "fastify"`},
				"fastify", "server.js imports fastify",
			},
			"koa": {
				files{"package.json": `{"dependencies": {"koa": "3"}}`, "app.js": `const Koa = require("koa")`},
				"koa", "app.js imports koa",
			},
			"a start script that runs what the build writes": {
				files{"package.json": `{"dependencies": {"polka": "1"}, "scripts": {"start": "NODE_ENV=production node --env-file .env dist/main.js"}}`},
				"node", "the start script runs dist/main.js",
			},
			"a file called server": {files{"server.js": ""}, "node", "has server.js"},
			"node's own server": {
				files{"index.mjs": `import { createServer } from "node:http"`},
				"node", "index.mjs imports node:http",
			},
			"a start script beside a framework that has its own": {
				files{"package.json": `{"dependencies": {"next": "16"}, "scripts": {"start": "node server.js"}}`},
				"nextjs", "package.json depends on next",
			},
			"nextjs": {
				files{"package.json": `{"dependencies": {"next": "16"}}`},
				"nextjs", "package.json depends on next",
			},
			"nextjs from its config": {
				files{"next.config.ts": ""},
				"nextjs", "has next.config.ts",
			},
			"nextjs with a custom express server": {
				files{"package.json": `{"dependencies": {"next": "16", "express": "5"}}`, "server.js": `require("express")`},
				"nextjs", "package.json depends on next",
			},
			"nextjs beside a stray pyproject.toml": {
				files{"package.json": `{"dependencies": {"next": "16"}}`, "pyproject.toml": ""},
				"nextjs", "package.json depends on next",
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
	})
	t.Run("refuses", func(t *testing.T) {
		for name, tc := range map[string]struct {
			files files
			err   string
		}{
			"an empty directory":             {files{}, "no framework detected"},
			"a package.json without an app":  {files{"package.json": `{}`, "index.js": ""}, "no framework detected"},
			"express no entrypoint imports":  {files{"package.json": `{"devDependencies": {"express": "5"}}`, "index.js": ""}, "no framework detected"},
			"a broken package.json":          {files{"package.json": `{`}, "package.json: "},
			"two languages":                  {files{"package.json": `{"dependencies": {"next": "16"}}`, "go.mod": "", "main.go": ""}, "matches several frameworks: nextjs (package.json depends on next), go (has go.mod and has main.go)"},
			"sveltekit from devDependencies": {files{"package.json": `{"devDependencies": {"@sveltejs/kit": "2"}}`}, "this is a SvelteKit app"},
			"a script node doesn't run":      {files{"package.json": `{"scripts": {"start": "vite preview"}}`, "src/index.js": ""}, "no framework detected"},
			"python":                         {files{"requirements.txt": "", "src/main.py": ""}, "this is a Python app"},
			"rust":                           {files{"Cargo.toml": "", "src/main.rs": ""}, "this is a Rust app"},
		} {
			t.Run(name, func(t *testing.T) {
				if _, err := detectIn(t, tc.files, ""); err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("err = %v, want one containing %q", err, tc.err)
				}
			})
		}
	})
	t.Run("a configured framework skips detection", func(t *testing.T) {
		ambiguous := files{"package.json": `{"dependencies": {"next": "16"}}`, "go.mod": "", "main.go": ""}

		got, err := detectIn(t, ambiguous, "express")
		if err != nil || got.Framework.ID != "express" || got.Evidence != "set in ocel.json" {
			t.Errorf("got %s (%s), %v", got.Framework.ID, got.Evidence, err)
		}
		if _, err := detectIn(t, ambiguous, "go"); err == nil || !strings.Contains(err.Error(), "this is a Go app") {
			t.Errorf("err = %v, want go refused as unsupported", err)
		}
	})
}

func TestRegistry(t *testing.T) {
	t.Run("is consistent", func(t *testing.T) {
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
	})
}
