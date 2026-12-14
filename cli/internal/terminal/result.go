package terminal

import (
	"fmt"
	"io"
	"os"

	"golang.org/x/term"
)

func (s *Screen) Result(out io.Writer, result string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.live.clear()
	s.printBlankLine()
	if file, ok := out.(*os.File); ok && term.IsTerminal(int(file.Fd())) {
		result = s.paint(bold, result)
	}
	fmt.Fprintln(out, result)
}
