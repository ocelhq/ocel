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
	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/pkg/resource"
)

func (s *Screen) ConfirmDestroy(ctx context.Context, in io.Reader, project provider.ProjectID, resources []resource.Resource) error {
	s.askAbout(project, resources, canAnswer(in))
	if !canAnswer(in) {
		return failure.New(failure.ConfirmationRequired, "destroying %s needs confirmation", project).WithHint("pass --yes")
	}
	answer, err := readLine(ctx, in)
	if !strings.HasSuffix(answer, "\n") {
		s.endQuestion()
	}
	if err != nil {
		return err
	}
	if typed := strings.TrimSpace(answer); typed != project.Name {
		return failure.New(failure.NotConfirmed, "%q isn't %q", typed, project.Name).WithHint("nothing was destroyed")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.print("")
	return nil
}

func (s *Screen) RefuseDestroyByAgent(project provider.ProjectID, resources []resource.Resource, command string) error {
	s.askAbout(project, resources, false)
	return failure.New(failure.ConfirmationRequired, "an agent can't destroy %s", project).WithHint("ask a person to run %s in their own terminal", command)
}

func (s *Screen) askAbout(project provider.ProjectID, resources []resource.Resource, ask bool) {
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
		s.lastLine = fmt.Sprintf("Type %s to destroy %s: ", s.paint(bold, project.Name), project)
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
