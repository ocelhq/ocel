package framework

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ocelhq/ocel/cli/internal/clierror"
	"github.com/ocelhq/ocel/cli/internal/source"
)

type Detection struct {
	Framework Framework
	Evidence  string
}

func Detect(dir source.Dir, configured ID) (Detection, error) {
	if configured != "" {
		return useConfigured(configured)
	}

	matches := withoutSuperseded(matching(dir))
	switch len(matches) {
	case 0:
		return Detection{}, clierror.New(clierror.FrameworkNotFound, "no framework detected in %s", dir.Path).
			WithHint("ocel deploys %s; if this is one of them, set \"framework\" in ocel.json", supported())
	case 1:
		return matches[0], requireBuilder(matches[0])
	default:
		return Detection{}, clierror.New(clierror.FrameworkAmbiguous, "%s matches several frameworks: %s", dir.Path, describe(matches)).
			WithHint("set \"framework\" in ocel.json")
	}
}

func useConfigured(id ID) (Detection, error) {
	f, ok := find(id)
	if !ok {
		return Detection{}, clierror.New(clierror.InvalidConfig, "unknown framework %q in ocel.json", id).WithHint("ocel deploys %s", supported())
	}
	detection := Detection{Framework: f, Evidence: "set in ocel.json"}
	return detection, requireBuilder(detection)
}

func matching(dir source.Dir) []Detection {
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

func requireBuilder(d Detection) error {
	if d.Framework.Builder == nil {
		return clierror.New(clierror.FrameworkUnsupported, "this is a %s app (%s), which ocel can't deploy yet", d.Framework.Name, d.Evidence).WithHint("ocel deploys %s", supported())
	}
	return nil
}

func supported() string {
	var ids []string
	for _, f := range registry {
		if f.Builder != nil {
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
