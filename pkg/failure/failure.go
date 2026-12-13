package failure

import "fmt"

type Error struct {
	Code    Code
	Message string
	Hint    string
	Output  string
	Cause   error
}

type WithoutHint struct {
	code    Code
	message string
}

func New(code Code, format string, args ...any) WithoutHint {
	return WithoutHint{code: code, message: fmt.Sprintf(format, args...)}
}

func (w WithoutHint) WithHint(format string, args ...any) *Error {
	return &Error{Code: w.code, Message: w.message, Hint: fmt.Sprintf(format, args...)}
}

func (e *Error) WithCause(cause error) *Error {
	e.Cause = cause
	return e
}

func (e *Error) WithOutput(output string) *Error {
	e.Output = output
	return e
}

func (e *Error) Error() string {
	if e.Cause == nil {
		return e.Message
	}
	return e.Message + ": " + e.Cause.Error()
}

func (e *Error) Unwrap() error { return e.Cause }
