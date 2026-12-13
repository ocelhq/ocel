package nextjsadapter

import (
	"embed"
	"errors"
)

//go:generate pnpm run build

//go:embed all:dist
var built embed.FS

func Script() ([]byte, error) {
	script, err := built.ReadFile("dist/adapter.mjs")
	if err != nil {
		return nil, errors.New("this ocel was built without its Next.js adapter; run mise run generate and build it again")
	}
	return script, nil
}
