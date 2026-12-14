package framework

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ocelhq/ocel/cli/internal/build"
	"github.com/ocelhq/ocel/cli/internal/source"
	"github.com/ocelhq/ocel/pkg/failure"
)

type Detection struct {
	Framework Framework
	Evidence  string
}

func Detect(dir source.Dir, configured ID) (Detection, error) {
	if configured != "" {
		return findConfigured(configured)
	}

	matches := withoutSuperseded(findMatches(dir))
	switch len(matches) {
	case 0:
		return Detection{}, failure.New(failure.FrameworkNotFound, "no framework detected in %s", dir.Path).
			WithHint("ocel deploys %s; if this is one of them, set \"framework\" in ocel.json", supported())
	case 1:
		return matches[0], nil
	default:
		return Detection{}, failure.New(failure.FrameworkAmbiguous, "%s matches several frameworks: %s", dir.Path, describe(matches)).
			WithHint("set \"framework\" in ocel.json")
	}
}

func findConfigured(id ID) (Detection, error) {
	f, ok := find(id)
	if !ok {
		return Detection{}, failure.New(failure.InvalidConfig, "unknown framework %q in ocel.json", id).WithHint("ocel deploys %s", supported())
	}
	return Detection{Framework: f, Evidence: "set in ocel.json"}, nil
}

func findMatches(dir source.Dir) []Detection {
	var matches []Detection
	for _, f := range registry {
		if evidence := f.detect(dir); evidence != "" {
			matches = append(matches, Detection{Framework: f, Evidence: evidence})
		}
	}
	return matches
}

func withoutSuperseded(matches []Detection) []Detection {
	var superseded []ID
	for _, m := range matches {
		superseded = append(superseded, m.Framework.supersedes...)
	}
	return slices.DeleteFunc(matches, func(m Detection) bool { return slices.Contains(superseded, m.Framework.ID) })
}

func (d Detection) ServerlessBuilder() (build.Builder, error) {
	if d.Framework.Serverless == nil {
		return nil, failure.New(failure.FrameworkUnsupported, "this is a %s app (%s), which ocel can't deploy yet", d.Framework.Name, d.Evidence).WithHint("ocel deploys %s", supported())
	}
	return d.Framework.Serverless, nil
}

func supported() string {
	var ids []string
	for _, f := range registry {
		if f.Serverless != nil {
			ids = append(ids, string(f.ID))
		}
	}
	return strings.Join(ids, ", ")
}

func describe(matches []Detection) string {
	var all []string
	for _, m := range matches {
		all = append(all, fmt.Sprintf("%s (%s)", m.Framework.ID, m.Evidence))
	}
	return strings.Join(all, ", ")
}
