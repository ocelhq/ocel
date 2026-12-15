package terminal

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/term"

	"github.com/ocelhq/ocel/pkg/progress"
	"github.com/ocelhq/ocel/pkg/resource"
)

type Screen struct {
	Verbose bool

	mu     sync.Mutex
	out    io.Writer
	colour bool
	live   *liveLine
	width  func() int

	held     []line
	listed   []resource.Resource
	lastLine string

	quit, stopped chan struct{}
}

type line struct {
	sign     string
	text     string
	resource resource.Resource
	muted    bool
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
	case progress.Created:
		s.printWhenStepEnds(e, line{sign: s.paint(green, "+"), resource: e.Resource, muted: true})
	case progress.Deleted:
		s.printWhenStepEnds(e, line{sign: s.paint(red, "-"), resource: e.Resource, muted: true})
	case progress.Warned:
		s.printWhenStepEnds(e, line{sign: s.paint(yellow, "!"), text: e.Text})
	case progress.Asked:
		first, rest, _ := strings.Cut(e.Text, "\n")
		s.print(s.paint(yellow, "!") + " " + first)
		for line := range strings.Lines(rest) {
			s.print("  " + strings.TrimSuffix(line, "\n"))
		}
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
	if e.Err == nil {
		s.held = slices.DeleteFunc(s.held, func(l line) bool { return slices.Contains(s.listed, l.resource) })
	}
	s.printAll(s.held)
	s.held = nil
}

func (s *Screen) printWhenStepEnds(e progress.Event, l line) {
	if e.Step == nil {
		s.printAll([]line{l})
		return
	}
	s.held = append(s.held, l)
}

func (s *Screen) printAll(lines []line) {
	width := 0
	for _, l := range lines {
		width = max(width, len(l.resource.Type))
	}
	for _, l := range lines {
		if l.resource.Type == "" {
			s.print(l.sign + " " + l.text)
			continue
		}
		text := fmt.Sprintf("%-*s  %s", width, l.resource.Type, l.resource.ID)
		if l.muted {
			text = s.paint(grey, text)
		}
		s.print("  " + l.sign + " " + text)
	}
}

func (s *Screen) print(line string) {
	s.hideLive()
	s.lastLine = line
	fmt.Fprintln(s.out, line)
}

func (s *Screen) printBlankLine() {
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
