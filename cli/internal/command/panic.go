package command

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"strings"
)

const modulePrefix = "github.com/ocelhq/ocel/"

type panicError struct {
	reason   any
	function string
}

func (e *panicError) Error() string { return fmt.Sprintf("panic: %v", e.reason) }

func recoverPanic(do func() error, report func(stack string)) (err error) {
	defer func() {
		if reason := recover(); reason != nil {
			report(string(debug.Stack()))
			err = &panicError{reason: reason, function: findPanicFunction()}
		}
	}()
	return do()
}

func findPanicFunction() string {
	callers := make([]uintptr, 256)
	frames := runtime.CallersFrames(callers[:runtime.Callers(0, callers)])
	found, isSearching := "", false
	for {
		frame, more := frames.Next()
		if frame.Function == "runtime.gopanic" {
			isSearching = true
		} else if function, isOurs := strings.CutPrefix(frame.Function, modulePrefix); isSearching && isOurs {
			found, isSearching = function, false
		}
		if !more {
			return found
		}
	}
}
