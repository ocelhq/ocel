package framework

import (
	"strings"

	"github.com/ocelhq/ocel/cli/internal/build/node"
	"github.com/ocelhq/ocel/cli/internal/source"
)

type detector func(source.Dir) (evidence string)

func dependsOn(packages ...string) detector {
	return func(dir source.Dir) string {
		for _, name := range packages {
			if dir.DependsOn(name) {
				return "package.json depends on " + name
			}
		}
		return ""
	}
}

func hasFile(files ...string) detector {
	return func(dir source.Dir) string {
		if found := dir.Existing(files); len(found) > 0 {
			return "has " + found[0]
		}
		return ""
	}
}

func importedByEntrypoint(name string, candidates []string) detector {
	return func(dir source.Dir) string {
		if !dir.DependsOn(name) {
			return ""
		}
		return importedBy(candidates, name)(dir)
	}
}

func importedBy(candidates []string, packages ...string) detector {
	return func(dir source.Dir) string {
		for _, name := range packages {
			if importing, _ := dir.SplitByImport(candidates, name); len(importing) > 0 {
				return importing[0] + " imports " + name
			}
		}
		return ""
	}
}

func startScriptRunsProgram(dir source.Dir) string {
	if program := node.ProgramOfStartScript(dir); program != "" {
		return "the start script runs " + program
	}
	return ""
}

func anyOf(detectors ...detector) detector {
	return func(dir source.Dir) string {
		for _, detect := range detectors {
			if evidence := detect(dir); evidence != "" {
				return evidence
			}
		}
		return ""
	}
}

func allOf(detectors ...detector) detector {
	return func(dir source.Dir) string {
		var all []string
		for _, detect := range detectors {
			evidence := detect(dir)
			if evidence == "" {
				return ""
			}
			all = append(all, evidence)
		}
		return strings.Join(all, " and ")
	}
}
