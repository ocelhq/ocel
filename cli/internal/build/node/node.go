package node

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ocelhq/ocel/cli/internal/build"
	"github.com/ocelhq/ocel/cli/internal/source"
	"github.com/ocelhq/ocel/pkg/buildoutput"
	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/progress"
)

type library struct {
	name           string
	findEntrypoint func(source.Dir) (entrypoint, error)
	needsOwnBuild  bool
}

var HTTPModules = []string{"node:http", "http", "node:http2", "http2", "node:https", "https"}

func Server(candidates []string) build.Builder {
	return library{
		findEntrypoint: func(dir source.Dir) (entrypoint, error) { return findServerEntrypoint(dir, candidates, HTTPModules...) },
	}.build
}

func ServerUsing(name string, candidates []string) build.Builder {
	return library{
		name:           name,
		findEntrypoint: func(dir source.Dir) (entrypoint, error) { return findServerEntrypoint(dir, candidates, name) },
	}.build
}

func Nest() build.Builder {
	return library{name: "@nestjs/core", findEntrypoint: findNestEntrypoint, needsOwnBuild: true}.build
}

func (l library) build(ctx context.Context, in build.Input) (buildoutput.Output, error) {
	dir, err := source.Read(in.AppDir)
	if err != nil {
		return buildoutput.Output{}, err
	}
	needed := slices.Sorted(maps.Keys(dir.Package.Dependencies))
	if l.name != "" {
		needed = append(needed, l.name)
	}
	ws, err := findWorkspace(in.AppDir, needed...)
	if err != nil {
		return buildoutput.Output{}, err
	}
	if dir.Package.Scripts["build"] != "" {
		if err := runBuildScript(ctx, in, ws.manager); err != nil {
			return buildoutput.Output{}, err
		}
	}

	entry, err := l.entrypoint(dir, in.Entrypoint)
	if err != nil {
		return buildoutput.Output{}, err
	}
	progress.Note(ctx, "entrypoint: %s", entry.file)
	if len(entry.alternatives) > 0 {
		progress.Warn(ctx, "using %s, not %s; set \"entrypoint\" in ocel.json to choose", entry.file, strings.Join(entry.alternatives, ", "))
	}

	external, err := configuredExternals(dir)
	if err != nil {
		return buildoutput.Output{}, err
	}
	program := program{file: filepath.Join(in.AppDir, entry.file), external: external.traceBoundaries()}
	if isTypeScript(entry.file) {
		program, err = compile(in.AppDir, entry.file, external)
		if err != nil {
			return buildoutput.Output{}, err
		}
	}

	files, err := trace(ctx, ws.root, in.AppDir, program)
	if err != nil {
		return buildoutput.Output{}, err
	}
	warnAboutWhatIsLeftOut(ctx, dir)
	if program.compiled == nil {
		files, err = external.filterTrace(files, defaultExternals, nil)
		if err != nil {
			return buildoutput.Output{}, err
		}
	}
	if err := install(ctx, in, external); err != nil {
		return buildoutput.Output{}, err
	}
	return writeFunction(ws.root, in.AppDir, in.FunctionDir, program, files)
}

func (l library) entrypoint(dir source.Dir, configured string) (entrypoint, error) {
	if configured != "" {
		if !dir.Has(configured) {
			return entrypoint{}, failure.New(failure.EntrypointNotFound, "entrypoint %q in ocel.json is not a file in %s", configured, dir.Path).
				WithHint("set it to the file that starts the server, relative to ocel.json")
		}
	} else {
		found, err := l.findEntrypoint(dir)
		if err != nil || !l.needsOwnBuild || !isTypeScript(found.file) {
			return found, err
		}
		configured = found.file
	}
	if l.needsOwnBuild && isTypeScript(configured) {
		return entrypoint{}, failure.New(failure.EntrypointNotFound, "%s is TypeScript, which %s apps compile themselves", configured, l.name).
			WithHint("add a \"build\" script to package.json, or set \"entrypoint\" in ocel.json to the compiled file")
	}
	return entrypoint{file: configured}, nil
}

func warnAboutWhatIsLeftOut(ctx context.Context, dir source.Dir) {
	if info, err := os.Stat(filepath.Join(dir.Path, "public")); err == nil && info.IsDir() {
		progress.Warn(ctx, "public/ left out: static files aren't supported yet")
	}
}
