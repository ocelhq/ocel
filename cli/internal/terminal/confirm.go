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
	"github.com/ocelhq/ocel/pkg/resource"
)

func (s *Screen) ConfirmDestroy(ctx context.Context, in io.Reader, app string, resources []resource.Resource) error {
	s.askAbout(app, resources, canAnswer(in))
	if !canAnswer(in) {
		return failure.New(failure.ConfirmationRequired, "destroying %s needs confirmation", app).WithHint("pass --yes")
	}
	answer, err := readLine(ctx, in)
	if !strings.HasSuffix(answer, "\n") {
		s.endQuestion()
	}
	if err != nil {
		return err
	}
	if typed := strings.TrimSpace(answer); typed != app {
		return failure.New(failure.NotConfirmed, "%q isn't %s", typed, app).WithHint("nothing was destroyed")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.print("")
	return nil
}

func (s *Screen) askAbout(app string, resources []resource.Resource, ask bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.live.clear()
	var lines []line
	for _, found := range resources {
		lines = append(lines, line{sign: s.paint(red, "-"), resource: found})
	}
	s.printAll(lines)
	s.listed = resources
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
