package framework

import "github.com/ocelhq/ocel/cli/internal/build"

type ID string

type Framework struct {
	ID      ID
	Name    string
	Builder build.Builder

	supersedes []ID
	detect     detector
}
