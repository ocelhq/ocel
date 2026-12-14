package framework

import (
	"slices"

	"github.com/ocelhq/ocel/cli/internal/build/node"
)

var (
	serverLibraries = []ID{"express", "hono", "fastify", "koa"}
	nodeServers     = append([]ID{"node"}, serverLibraries...)

	serverEntrypoints = scriptFiles("app", "index", "server", "src/app", "src/index", "src/server")
	nestEntrypoints   = scriptFiles("src/main", "src/app", "src/index", "src/server", "main", "app", "index", "server")
)

var registry = []Framework{
	{
		ID:         "nextjs",
		Name:       "Next.js",
		Serverless: node.Nextjs(),
		Variables:  node.NextjsVariables,
		supersedes: nodeServers,
		detect: anyOf(
			dependsOn("next"),
			hasFile("next.config.js", "next.config.mjs", "next.config.ts"),
		),
	},
	{ID: "nuxt", Name: "Nuxt", supersedes: nodeServers, detect: dependsOn("nuxt", "nuxt3", "nuxt-edge", "nuxt-nightly")},
	{ID: "sveltekit", Name: "SvelteKit", supersedes: nodeServers, detect: dependsOn("@sveltejs/kit")},
	{ID: "astro", Name: "Astro", supersedes: nodeServers, detect: dependsOn("astro")},
	{ID: "react-router", Name: "React Router", supersedes: nodeServers, detect: dependsOn("@react-router/dev")},
	{ID: "tanstack-start", Name: "TanStack Start", supersedes: nodeServers, detect: dependsOn("@tanstack/react-start", "@tanstack/solid-start")},
	{ID: "nestjs", Name: "NestJS", Serverless: node.Nest(), Variables: node.Variables, supersedes: nodeServers, detect: importedByEntrypoint("@nestjs/core", nestEntrypoints)},

	{
		ID:         "express",
		Name:       "Express",
		Serverless: node.Express(serverEntrypoints),
		Variables:  node.Variables,
		supersedes: []ID{"node"},
		detect:     importedByEntrypoint("express", serverEntrypoints),
	},
	{ID: "hono", Name: "Hono", supersedes: []ID{"node"}, detect: importedByEntrypoint("hono", serverEntrypoints)},
	{ID: "fastify", Name: "Fastify", supersedes: []ID{"node"}, detect: importedByEntrypoint("fastify", serverEntrypoints)},
	{ID: "koa", Name: "Koa", supersedes: []ID{"node"}, detect: importedByEntrypoint("koa", serverEntrypoints)},
	{ID: "node", Name: "Node.js", detect: hasFile(scriptFiles("server", "src/server")...)},

	{ID: "python", Name: "Python", detect: allOf(
		hasFile("pyproject.toml", "requirements.txt", "Pipfile"),
		hasFile(pythonEntrypoints()...),
	)},
	{ID: "go", Name: "Go", detect: allOf(
		hasFile("go.mod"),
		hasFile("main.go", "cmd/api/main.go", "cmd/server/main.go"),
	)},
	{ID: "rust", Name: "Rust", detect: allOf(
		hasFile("Cargo.toml"),
		hasFile("src/main.rs"),
	)},
}

func scriptFiles(names ...string) []string {
	var files []string
	for _, name := range names {
		for _, extension := range []string{"js", "cjs", "mjs", "ts", "cts", "mts"} {
			files = append(files, name+"."+extension)
		}
	}
	return files
}

func pythonEntrypoints() []string {
	var files []string
	for _, dir := range []string{"", "src/", "app/"} {
		for _, name := range []string{"app", "index", "server", "main", "wsgi", "asgi"} {
			files = append(files, dir+name+".py")
		}
	}
	return files
}

func find(id ID) (Framework, bool) {
	at := slices.IndexFunc(registry, func(f Framework) bool { return f.ID == id })
	if at < 0 {
		return Framework{}, false
	}
	return registry[at], true
}
