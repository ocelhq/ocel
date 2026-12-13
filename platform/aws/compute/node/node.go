package node

import (
	"embed"
	"errors"
)

//go:generate pnpm run build

//go:embed all:dist
var built embed.FS

func Platform() ([]byte, error) {
	platform, err := built.ReadFile("dist/platform.mjs")
	if err != nil {
		return nil, errors.New("this ocel was built without its AWS runtime; run mise run generate and build it again")
	}
	return platform, nil
}
