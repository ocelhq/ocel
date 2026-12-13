package terminal

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/ocelhq/ocel/pkg/failure"
)

func (s *Screen) ConfirmDestroy(ctx context.Context, in io.Reader, app string, resources []string) error {
	s.askAbout(app, resources, canAnswer(in))
	if !canAnswer(in) {
		return failure.New(failure.ConfirmationRequired, "nobody can confirm this here").WithHint("pass --yes to destroy %s without being asked", app)
	}
	line, err := readLine(ctx, in)
	if !strings.HasSuffix(line, "\n") {
		s.endQuestion()
	}
	if err != nil {
		return err
	}
	if strings.TrimSpace(line) != app {
		return failure.New(failure.NotConfirmed, "that isn't %s", app).WithHint("nothing was destroyed; run ocel destroy again to retry")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.print("")
	return nil
}

func (s *Screen) askAbout(app string, resources []string, ask bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.live.clear()
	s.print("This destroys " + s.paint(bold, app) + ", and deploying again won't bring back its URL or releases:")
	for _, resource := range resources {
		s.print("  " + resource)
	}
	if ask {
		s.print("")
		s.lastLine = "Type " + s.paint(bold, app) + " to destroy it: "
		fmt.Fprint(s.out, s.lastLine)
	}
}

func (s *Screen) endQuestion() {
	s.mu.Lock()
	defer s.mu.Unlock()
	fmt.Fprintln(s.out)
}

var canAnswer = func(in io.Reader) bool {
	file, ok := in.(*os.File)
	return ok && term.IsTerminal(int(file.Fd()))
}

func readLine(ctx context.Context, in io.Reader) (string, error) {
	answered := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(in).ReadString('\n')
		answered <- line
	}()
	select {
	case <-ctx.Done():
		return "", context.Cause(ctx)
	case line := <-answered:
		return line, nil
	}
}
