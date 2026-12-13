package terminal

import (
	"fmt"
	"time"

	"github.com/ocelhq/ocel/pkg/progress"
)

const (
	frameInterval = 80 * time.Millisecond
	minWidth      = 20

	clearLine  = "\r\x1b[K"
	hideCursor = "\x1b[?25l"
	showCursor = "\x1b[?25h"
)

var frames = []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")

type liveLine struct {
	step    string
	detail  string
	started time.Time
	frame   int
	drawn   bool
}

func (l *liveLine) update(e progress.Event) {
	if l == nil {
		return
	}
	switch outermost := e.Step.Outermost(); {
	case outermost == nil:
		if l.step != e.Text {
			l.step, l.detail, l.started = e.Text, "", e.At
		}
	case e.Kind == progress.StepStarted && e.Step == outermost:
		l.step, l.detail, l.started = e.Text, "", e.At
	default:
		l.step, l.detail = outermost.Name, e.Text
	}
}

func (l *liveLine) end(e progress.Event) {
	switch {
	case l == nil:
	case e.Step.Parent == nil:
		l.clear()
	default:
		l.detail = ""
	}
}

func (l *liveLine) clear() {
	if l != nil {
		l.step, l.detail = "", ""
	}
}

func (l *liveLine) text(width int, now time.Time) (text, took string) {
	took = duration(now.Sub(l.started))
	text = l.step
	if l.detail != "" {
		text += " › " + l.detail
	}
	room := width - len(took) - 6
	if runes := []rune(text); len(runes) > room {
		text = string(runes[:room-1]) + "…"
	}
	return text, took
}

func (s *Screen) animate() {
	defer close(s.stopped)
	ticker := time.NewTicker(frameInterval)
	defer ticker.Stop()
	for {
		select {
		case <-s.quit:
			return
		case <-ticker.C:
			s.mu.Lock()
			s.live.frame++
			s.drawLive()
			s.mu.Unlock()
		}
	}
}

func (s *Screen) drawLive() {
	if s.live == nil || s.live.step == "" {
		return
	}
	width := s.width()
	if width < minWidth {
		s.hideLive()
		return
	}
	text, took := s.live.text(width, time.Now())
	if !s.live.drawn {
		fmt.Fprint(s.out, hideCursor)
		s.live.drawn = true
	}
	fmt.Fprint(s.out, clearLine, s.paint(cyan, string(frames[s.live.frame%len(frames)])), " ", text, "  ", s.paint(grey, took))
}

func (s *Screen) hideLive() {
	if s.live != nil && s.live.drawn {
		fmt.Fprint(s.out, clearLine, showCursor)
		s.live.drawn = false
	}
}
