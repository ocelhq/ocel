package nextjsruntime

import (
	"embed"
	"errors"
)

//go:generate pnpm run build

//go:embed all:dist
var built embed.FS

func Server() ([]byte, error) {
	server, err := built.ReadFile("dist/server.mjs")
	if err != nil {
		return nil, errors.New("this ocel was built without its Next.js runtime; run mise run generate and build it again")
	}
	return server, nil
}
