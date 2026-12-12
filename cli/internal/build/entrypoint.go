package build

import (
	"fmt"
	"strings"

	"github.com/ocelhq/ocel/cli/internal/source"
)

type entrypoint struct {
	file         string
	alternatives []string
}

func findEntrypoint(dir source.Dir, configured, library string, candidates []string) (entrypoint, error) {
	if configured != "" {
		if !dir.Has(configured) {
			return entrypoint{}, fmt.Errorf("entrypoint %q in ocel.json is not a file in %s", configured, dir.Path)
		}
		return entrypoint{file: configured}, nil
	}

	importing, others := dir.SplitByImport(candidates, library)
	if len(importing) > 0 {
		return entrypoint{file: importing[0], alternatives: importing[1:]}, nil
	}
	if dir.Has(dir.Package.Main) {
		return entrypoint{file: dir.Package.Main}, nil
	}
	if len(others) > 0 {
		return entrypoint{}, fmt.Errorf("no entrypoint imports %s (found %s); set \"entrypoint\" for the app in ocel.json", library, strings.Join(others, ", "))
	}
	return entrypoint{}, fmt.Errorf("no entrypoint found in %s (looked for %s); set \"entrypoint\" for the app in ocel.json", dir.Path, strings.Join(candidates, ", "))
}
