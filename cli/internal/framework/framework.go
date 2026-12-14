package framework

import "github.com/ocelhq/ocel/cli/internal/build"

type ID string

type Framework struct {
	ID         ID
	Name       string
	Serverless build.Builder
	Variables  build.VariablesReader

	supersedes []ID
	detect     detector
}
