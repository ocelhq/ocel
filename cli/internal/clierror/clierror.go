package clierror

import (
	"errors"
	"fmt"
	"io"

	"github.com/ocelhq/ocel/cli/internal/interrupt"
	"github.com/ocelhq/ocel/pkg/provider"
)

type Code string

const (
	InvalidUsage             Code = "invalid_usage"
	InvalidConfig            Code = "invalid_config"
	InvalidDirectory         Code = "invalid_directory"
	NoProvider               Code = "no_provider"
	UnknownProvider          Code = "unknown_provider"
	FrameworkNotFound        Code = "framework_not_found"
	FrameworkAmbiguous       Code = "framework_ambiguous"
	FrameworkUnsupported     Code = "framework_unsupported"
	EntrypointNotFound       Code = "entrypoint_not_found"
	BuildFailed              Code = "build_failed"
	NameTaken                Code = "name_taken"
	NodeMissing              Code = "node_missing"
	DependenciesMissing      Code = "dependencies_missing"
	NativeModuleIncompatible Code = "native_module_incompatible"
)

const (
	ExitFailure = 1
	ExitUsage   = 2
)

type Error struct {
	Code    Code
	Message string
	Hint    string
	Cause   error
}

func (e *Error) Error() string {
	if e.Cause == nil {
		return e.Message
	}
	return e.Message + ": " + e.Cause.Error()
}

func (e *Error) Unwrap() error { return e.Cause }

func New(code Code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

func (e *Error) WithHint(format string, args ...any) *Error {
	e.Hint = fmt.Sprintf(format, args...)
	return e
}

func (e *Error) WithCause(cause error) *Error {
	e.Cause = cause
	return e
}

func ExitCode(err error) int {
	var coded *Error
	switch {
	case err == nil:
		return 0
	case errors.Is(err, interrupt.Err):
		return interrupt.ExitCode
	case errors.As(err, &coded) && coded.Code == InvalidUsage:
		return ExitUsage
	default:
		return ExitFailure
	}
}

func Print(w io.Writer, err error) {
	if errors.Is(err, interrupt.Err) {
		fmt.Fprintln(w, "Interrupted")
		return
	}

	code, hint := describe(err)
	if code == "" {
		fmt.Fprintf(w, "Error: %v\n", err)
		return
	}
	fmt.Fprintf(w, "Error: %v (%s)\n", err, code)
	if hint != "" {
		fmt.Fprintf(w, "Hint: %s\n", hint)
	}
}

func describe(err error) (code Code, hint string) {
	var coded *Error
	if errors.As(err, &coded) {
		return coded.Code, coded.Hint
	}
	var failure *provider.Error
	if errors.As(err, &failure) {
		return "provider_" + Code(failure.Kind), failure.Hint
	}
	return "", ""
}
