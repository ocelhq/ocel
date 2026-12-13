package progress

import (
	"bytes"
	"context"
	"regexp"
	"strings"
	"sync"
	"unicode"
)

type Output struct {
	ctx     context.Context
	mu      sync.Mutex
	partial []byte
	all     strings.Builder
}

func NewOutput(ctx context.Context) *Output { return &Output{ctx: ctx} }

func (o *Output) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.partial = append(o.partial, p...)
	for {
		line, rest, found := bytes.Cut(o.partial, []byte("\n"))
		if !found {
			return len(p), nil
		}
		o.print(string(line))
		o.partial = rest
	}
}

func (o *Output) Finish() (all string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.partial) > 0 {
		o.print(string(o.partial))
		o.partial = nil
	}
	return o.all.String()
}

func (o *Output) print(line string) {
	line = withoutControls(line)
	o.all.WriteString(line + "\n")
	emit(o.ctx, Printed, line, nil)
}

var escapeSequence = regexp.MustCompile(`\x1b(\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(\x07|\x1b\\)|[@-Z\\^_])`)

func withoutControls(line string) string {
	line = strings.TrimSuffix(line, "\r")
	line = line[strings.LastIndex(line, "\r")+1:]
	return strings.Map(func(r rune) rune {
		if r != '\t' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, escapeSequence.ReplaceAllString(line, ""))
}
