package node

import (
	"path"
	"slices"
	"strings"

	"github.com/ocelhq/ocel/cli/internal/clierror"
	"github.com/ocelhq/ocel/cli/internal/source"
)

const entrypointHint = "set \"entrypoint\" in ocel.json"

type entrypoint struct {
	file         string
	alternatives []string
}

func findExpressEntrypoint(dir source.Dir, candidates []string) (entrypoint, error) {
	if file := fileRunByScript(dir, "start:prod", "start"); file != "" {
		return entrypoint{file: file}, nil
	}
	if dir.Has(dir.Package.Main) {
		return entrypoint{file: dir.Package.Main}, nil
	}

	importing, others := dir.SplitByImport(candidates, "express")
	if len(importing) > 0 {
		return entrypoint{file: importing[0], alternatives: importing[1:]}, nil
	}
	if len(others) > 0 {
		return entrypoint{}, clierror.New(clierror.EntrypointNotFound, "no entrypoint imports express (found %s)", strings.Join(others, ", ")).WithHint(entrypointHint)
	}
	return entrypoint{}, clierror.New(clierror.EntrypointNotFound, "no entrypoint found in %s", dir.Path).WithHint(entrypointHint)
}

func findNestEntrypoint(dir source.Dir) (entrypoint, error) {
	if file := fileRunByScript(dir, "start:prod", "start"); file != "" {
		return entrypoint{file: file}, nil
	}
	if built := dir.Existing([]string{"dist/main.js", "dist/src/main.js"}); len(built) > 0 {
		return entrypoint{file: built[0], alternatives: built[1:]}, nil
	}
	return entrypoint{}, clierror.New(clierror.EntrypointNotFound, "the build left no dist/main.js in %s", dir.Path).
		WithHint("add a \"build\" script that runs nest build, or set \"entrypoint\" in ocel.json")
}

var (
	programRunners    = []string{"node", "nodemon", "tsx", "ts-node", "ts-node-dev", "bun"}
	flagsWithArgument = []string{"-r", "--require", "--import", "--loader", "--experimental-loader", "--env-file", "-P", "--project"}
)

func fileRunByScript(dir source.Dir, scripts ...string) string {
	for _, name := range scripts {
		commands := strings.Split(dir.Package.Scripts[name], "&&")
		if file := fileRunByCommand(dir, strings.Fields(commands[len(commands)-1])); file != "" {
			return file
		}
	}
	return ""
}

func fileRunByCommand(dir source.Dir, words []string) string {
	runner := slices.IndexFunc(words, func(word string) bool { return slices.Contains(programRunners, word) })
	if runner < 0 {
		return ""
	}
	skipNext := false
	for _, word := range words[runner+1:] {
		switch {
		case skipNext:
			skipNext = false
		case strings.HasPrefix(word, "-"):
			skipNext = slices.Contains(flagsWithArgument, word)
		default:
			if file := resolveScriptFile(dir, strings.Trim(word, `"'`)); file != "" {
				return file
			}
		}
	}
	return ""
}

func resolveScriptFile(dir source.Dir, name string) string {
	name = path.Clean(name)
	if name == "." {
		name = dir.Package.Main
	}
	for _, suffix := range []string{"", ".js", ".cjs", ".mjs", "/index.js"} {
		if dir.Has(name + suffix) {
			return name + suffix
		}
	}
	return ""
}
