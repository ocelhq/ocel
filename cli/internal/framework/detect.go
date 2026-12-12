package framework

import (
	"fmt"
	"slices"
	"strings"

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
		return Detection{}, fmt.Errorf("no framework detected in %s (supported: %s); if this is one of them, set \"framework\" for the app in ocel.json", dir.Path, supported())
	case 1:
		return matches[0], requireBuilder(matches[0].Framework)
	default:
		return Detection{}, fmt.Errorf("%s matches several frameworks: %s; set \"framework\" for the app in ocel.json", dir.Path, describe(matches))
	}
}

func useConfigured(id ID) (Detection, error) {
	f, ok := find(id)
	if !ok {
		return Detection{}, fmt.Errorf("unknown framework %q in ocel.json (supported: %s)", id, supported())
	}
	return Detection{Framework: f, Evidence: "set in ocel.json"}, requireBuilder(f)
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

func requireBuilder(f Framework) error {
	if f.Builder == nil {
		return fmt.Errorf("this is a %s app, which ocel cannot deploy yet (supported: %s)", f.Name, supported())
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
