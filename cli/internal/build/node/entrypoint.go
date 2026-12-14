package node

import (
	"path"
	"slices"
	"strings"

	"github.com/ocelhq/ocel/cli/internal/source"
	"github.com/ocelhq/ocel/pkg/failure"
)

const entrypointHint = "set \"entrypoint\" in ocel.json"

type entrypoint struct {
	file         string
	alternatives []string
}

func findServerEntrypoint(dir source.Dir, candidates []string, packages ...string) (entrypoint, error) {
	if file := fileRunByScript(dir, startScripts...); file != "" {
		return entrypoint{file: file}, nil
	}
	if dir.Has(dir.Package.Main) {
		return entrypoint{file: dir.Package.Main}, nil
	}
	importing, others := dir.SplitByImport(candidates, packages...)
	if len(importing) > 0 {
		return entrypoint{file: importing[0], alternatives: importing[1:]}, nil
	}
	if servers := slices.DeleteFunc(others, func(file string) bool { return !IsNamedServer(file) }); len(servers) > 0 {
		return entrypoint{file: servers[0], alternatives: servers[1:]}, nil
	}
	if script := ProgramOfStartScript(dir); script != "" {
		return entrypoint{}, failure.New(failure.EntrypointNotFound, "the start script runs %s, which isn't there", script).
			WithHint("add a \"build\" script that writes it, or %s", entrypointHint)
	}
	return entrypoint{}, failure.New(failure.EntrypointNotFound, "no entrypoint found in %s", dir.Path).WithHint(entrypointHint)
}

func IsNamedServer(file string) bool {
	return strings.TrimSuffix(path.Base(file), path.Ext(file)) == "server"
}

func findNestEntrypoint(dir source.Dir) (entrypoint, error) {
	if file := fileRunByScript(dir, startScripts...); file != "" {
		return entrypoint{file: file}, nil
	}
	if built := dir.Existing([]string{"dist/main.js", "dist/src/main.js"}); len(built) > 0 {
		return entrypoint{file: built[0], alternatives: built[1:]}, nil
	}
	return entrypoint{}, failure.New(failure.EntrypointNotFound, "the build left no dist/main.js in %s", dir.Path).
		WithHint("add a \"build\" script that runs nest build, or set \"entrypoint\" in ocel.json")
}

var (
	startScripts      = []string{"start:prod", "start"}
	programRunners    = []string{"node", "nodemon", "tsx", "ts-node", "ts-node-dev", "bun"}
	flagsWithArgument = []string{"-r", "--require", "--import", "--loader", "--experimental-loader", "--env-file", "-P", "--project"}
)

func fileRunByScript(dir source.Dir, scripts ...string) string {
	for _, name := range scripts {
		for _, argument := range programArguments(dir.Package.Scripts[name]) {
			if file := resolveScriptFile(dir, argument); file != "" {
				return file
			}
		}
	}
	return ""
}

func ProgramOfStartScript(dir source.Dir) string {
	for _, name := range startScripts {
		for _, argument := range programArguments(dir.Package.Scripts[name]) {
			if argument == "." || strings.Contains(argument, "/") || path.Ext(argument) != "" || resolveScriptFile(dir, argument) != "" {
				return argument
			}
		}
	}
	return ""
}

func programArguments(script string) []string {
	commands := strings.Split(script, "&&")
	words := strings.Fields(commands[len(commands)-1])
	runner := slices.IndexFunc(words, func(word string) bool { return slices.Contains(programRunners, word) })
	if runner < 0 {
		return nil
	}
	var arguments []string
	skipNext := false
	for _, word := range words[runner+1:] {
		switch {
		case skipNext:
			skipNext = false
		case strings.HasPrefix(word, "-"):
			skipNext = slices.Contains(flagsWithArgument, word)
		default:
			arguments = append(arguments, strings.Trim(word, `"'`))
		}
	}
	return arguments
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
