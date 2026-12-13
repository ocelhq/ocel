package nodetracer

import (
	"embed"
	"errors"
)

//go:generate pnpm run build

//go:embed all:dist
var built embed.FS

func Script() ([]byte, error) {
	script, err := built.ReadFile("dist/index.mjs")
	if err != nil {
		return nil, errors.New("this ocel was built without its tracer; run mise run generate and build it again")
	}
	return script, nil
}
