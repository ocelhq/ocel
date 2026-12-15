package apierror

import (
	"context"
	"errors"
	"net"
	"testing"

	"github.com/aws/smithy-go"

	"github.com/ocelhq/ocel/pkg/failure"
)

func TestWrap(t *testing.T) {
	t.Run("names what kind of failure it was", func(t *testing.T) {
		api := func(code string) error { return &smithy.GenericAPIError{Code: code, Message: "details"} }
		for name, tc := range map[string]struct {
			err  error
			code failure.Code
		}{
			"missing permission":  {api("AccessDeniedException"), failure.PermissionMissing},
			"expired credentials": {api("ExpiredToken"), failure.NotSignedIn},
			"no credentials":      {errors.New("get identity: get credentials: failed to refresh cached credentials"), failure.NotSignedIn},
			"throttled":           {api("ThrottlingException"), failure.PlatformBusy},
			"over a limit":        {api("ServiceQuotaExceededException"), failure.LimitReached},
			"no network":          {&net.DNSError{Err: "no such host"}, failure.PlatformUnavailable},
		} {
			t.Run(name, func(t *testing.T) {
				var known *failure.Error
				if err := Wrap(tc.err, "create the role"); !errors.As(err, &known) || known.Code != tc.code || known.Hint == "" {
					t.Errorf("got %#v, want code %s with a hint", err, tc.code)
				}
			})
		}
	})
	t.Run("keeps what it does not understand", func(t *testing.T) {
		for _, cause := range []error{errors.New("disk full"), context.Canceled} {
			var known *failure.Error
			if err := Wrap(cause, "create the role"); errors.As(err, &known) || !errors.Is(err, cause) {
				t.Errorf("got %#v", err)
			}
		}
		if Wrap(nil, "create the role") != nil {
			t.Error("a success became an error")
		}
	})
}
