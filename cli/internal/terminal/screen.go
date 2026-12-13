package terminal

import (
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"golang.org/x/term"

	"github.com/ocelhq/ocel/pkg/progress"
)

type Screen struct {
	Verbose bool

	mu     sync.Mutex
	out    io.Writer
	colour bool
	live   *liveLine
	width  func() int

	held     []string
	lastLine string

	quit, stopped chan struct{}
}

func Open(out io.Writer) *Screen {
	s := &Screen{out: out, quit: make(chan struct{}), stopped: make(chan struct{})}
	file, ok := out.(*os.File)
	if !ok || !term.IsTerminal(int(file.Fd())) || os.Getenv("TERM") == "dumb" || !understandsEscapes(file) {
		close(s.stopped)
		return s
	}
	s.colour = os.Getenv("NO_COLOR") == ""
	s.width = func() int {
		width, _, err := term.GetSize(int(file.Fd()))
		if err != nil {
			return 0
		}
		return width
	}
	if s.width() < minWidth {
		close(s.stopped)
		return s
	}
	s.live = &liveLine{}
	go s.animate()
	return s
}

func (s *Screen) Close() {
	select {
	case <-s.quit:
		return
	default:
		close(s.quit)
	}
	<-s.stopped
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hideLive()
}

func (s *Screen) Observe(e progress.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch e.Kind {
	case progress.Announced:
		s.print(s.paint(grey, e.Text))
		s.print("")
	case progress.StepStarted:
		s.startStep(e)
	case progress.StepUpdated:
		s.live.update(e)
	case progress.StepEnded:
		s.endStep(e)
	case progress.Changed:
		s.hold(e, s.paint(grey, "  "+e.Text))
	case progress.Warned:
		s.hold(e, s.paint(yellow, "!")+" "+e.Text)
	case progress.Noted, progress.Printed:
		if s.Verbose {
			s.print(s.paint(grey, "  "+e.Text))
		}
	}
	s.drawLive()
}

func (s *Screen) startStep(e progress.Event) {
	s.live.update(e)
	switch {
	case e.Step.Parent != nil && s.Verbose:
		s.print(s.paint(grey, "  "+e.Text))
	case e.Step.Parent == nil && s.live == nil:
		s.print(e.Text)
	}
}

func (s *Screen) endStep(e progress.Event) {
	s.live.end(e)
	if e.Step.Parent != nil {
		return
	}
	took := duration(e.At.Sub(e.Step.Started))
	switch {
	case e.Err == nil:
		s.print(s.paint(green, "✓") + " " + e.Text + "  " + s.paint(grey, took))
	case wasInterrupted(e.Err):
		s.print(s.paint(yellow, "!") + " " + e.Text + "  " + s.paint(grey, "stopped after "+took))
	default:
		s.print(s.paint(red, "✗") + " " + e.Text + "  " + s.paint(grey, took))
	}
	for _, line := range s.held {
		s.print(line)
	}
	s.held = nil
}

func (s *Screen) hold(e progress.Event, line string) {
	if e.Step == nil {
		s.print(line)
		return
	}
	s.held = append(s.held, line)
}

func (s *Screen) print(line string) {
	s.hideLive()
	s.lastLine = line
	fmt.Fprintln(s.out, line)
}

func (s *Screen) leaveGap() {
	if s.lastLine != "" {
		s.print("")
	}
}

func duration(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
}
