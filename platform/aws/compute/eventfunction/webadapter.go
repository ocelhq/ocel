package eventfunction

import (
	"embed"
	"encoding/json"
	"errors"

	"github.com/ocelhq/ocel/platform/aws/compute"
)

//go:generate env CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o webadapter/dist/webadapter ./webadapter

//go:embed all:webadapter/dist
var built embed.FS

const webAdapterPath = compute.RuntimeDir + "/webadapter"

func webAdapter() ([]compute.File, error) {
	binary, err := built.ReadFile("webadapter/dist/webadapter")
	if err != nil {
		return nil, errors.New("this ocel was built without its web adapter; run go generate ./... and build it again")
	}
	command, err := json.Marshal([]string{"/var/lang/bin/node", compute.StartFile})
	if err != nil {
		return nil, err
	}
	return []compute.File{
		{Path: webAdapterPath, Mode: 0o755, Content: binary},
		{Path: compute.RuntimeDir + "/command.json", Mode: 0o644, Content: command},
	}, nil
}
