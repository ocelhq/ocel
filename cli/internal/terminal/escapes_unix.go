//go:build unix

package terminal

import "os"

func understandsEscapes(*os.File) bool { return true }
