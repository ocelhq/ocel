package provider

import "fmt"

type ErrorKind string

const (
	Denied      ErrorKind = "denied"
	Busy        ErrorKind = "busy"
	Unavailable ErrorKind = "unavailable"
	Unsupported ErrorKind = "unsupported"
	Unhealthy   ErrorKind = "unhealthy"
)

type Error struct {
	Kind    ErrorKind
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

func Errorf(kind ErrorKind, format string, args ...any) *Error {
	return &Error{Kind: kind, Message: fmt.Sprintf(format, args...)}
}
