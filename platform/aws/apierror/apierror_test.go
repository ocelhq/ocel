package apierror

import (
	"context"
	"errors"
	"net"
	"testing"

	"github.com/aws/smithy-go"

	"github.com/ocelhq/ocel/pkg/provider"
)

func TestWrapNamesWhatKindOfFailureItWas(t *testing.T) {
	api := func(code string) error { return &smithy.GenericAPIError{Code: code, Message: "details"} }
	for name, tc := range map[string]struct {
		err  error
		kind provider.ErrorKind
	}{
		"missing permission":  {api("AccessDeniedException"), provider.Denied},
		"expired credentials": {api("ExpiredToken"), provider.Denied},
		"no credentials":      {errors.New("get identity: get credentials: failed to refresh cached credentials"), provider.Denied},
		"throttled":           {api("ThrottlingException"), provider.Busy},
		"over a limit":        {api("ServiceQuotaExceededException"), provider.Unsupported},
		"no network":          {&net.DNSError{Err: "no such host"}, provider.Unavailable},
	} {
		t.Run(name, func(t *testing.T) {
			var failure *provider.Error
			if err := Wrap(tc.err, "create the role"); !errors.As(err, &failure) || failure.Kind != tc.kind || failure.Hint == "" {
				t.Errorf("got %#v, want kind %s with a hint", err, tc.kind)
			}
		})
	}
}

func TestWrapKeepsWhatItDoesNotUnderstand(t *testing.T) {
	for _, cause := range []error{errors.New("disk full"), context.Canceled} {
		var failure *provider.Error
		if err := Wrap(cause, "create the role"); errors.As(err, &failure) || !errors.Is(err, cause) {
			t.Errorf("got %#v", err)
		}
	}
	if Wrap(nil, "create the role") != nil {
		t.Error("a success became an error")
	}
}
