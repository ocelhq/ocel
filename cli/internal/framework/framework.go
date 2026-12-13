package framework

import "github.com/ocelhq/ocel/cli/internal/build"

type ID string

type Framework struct {
	ID         ID
	Name       string
	Serverless build.Builder

	supersedes []ID
	detect     detector
}
