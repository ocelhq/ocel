package apierror

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"

	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/smithy-go"

	"github.com/ocelhq/ocel/pkg/provider"
)

const signInHint = "sign in to AWS again, or set AWS_PROFILE to a profile that is signed in"

var (
	badCredentials = []string{"ExpiredToken", "ExpiredTokenException", "InvalidClientTokenId", "UnrecognizedClientException", "InvalidAccessKeyId", "SignatureDoesNotMatch", "AuthFailure"}
	denied         = []string{"AccessDenied", "AccessDeniedException", "UnauthorizedOperation", "Forbidden"}
	busy           = []string{"Throttling", "ThrottlingException", "TooManyRequestsException", "SlowDown", "RequestLimitExceeded", "ResourceConflictException", "ConflictException", "OperationAborted", "ConcurrentModification"}
	overLimit      = []string{"ServiceQuotaExceededException", "LimitExceeded", "LimitExceededException", "CodeStorageExceededException", "TooManyBuckets"}
)

func Wrap(err error, format string, args ...any) error {
	var already *provider.Error
	if err == nil || errors.As(err, &already) {
		return err
	}
	doing := "can't " + fmt.Sprintf(format, args...)
	if errors.Is(err, context.Canceled) {
		return fmt.Errorf("%s: %w", doing, err)
	}

	if strings.Contains(err.Error(), "get identity: get credentials") {
		return &provider.Error{Kind: provider.Denied, Message: "no AWS credentials found", Hint: "run aws configure, or set AWS_PROFILE"}
	}

	kind, hint := classify(err)
	if kind == "" {
		return fmt.Errorf("%s: %w", doing, err)
	}
	return &provider.Error{Kind: kind, Message: doing, Hint: hint, Cause: readable(err)}
}

func classify(err error) (kind provider.ErrorKind, hint string) {
	switch code := Code(err); {
	case slices.Contains(badCredentials, code):
		return provider.Denied, signInHint
	case slices.Contains(denied, code):
		return provider.Denied, "ask for the permission AWS names above"
	case slices.Contains(busy, code):
		return provider.Busy, "try again in a minute"
	case slices.Contains(overLimit, code):
		return provider.Unsupported, "raise the limit in the AWS Service Quotas console"
	}

	var response *awshttp.ResponseError
	var network net.Error
	if errors.As(err, &response) && response.HTTPStatusCode() >= 500 || errors.As(err, &network) {
		return provider.Unavailable, "check https://health.aws.amazon.com and your connection, then try again"
	}
	return "", ""
}

func readable(err error) error {
	var api smithy.APIError
	if errors.As(err, &api) && api.ErrorMessage() != "" {
		return errors.New(api.ErrorMessage())
	}
	return err
}

func Code(err error) string {
	var api smithy.APIError
	if errors.As(err, &api) {
		return api.ErrorCode()
	}
	return ""
}

func IsNotFound(err error) bool {
	return slices.Contains([]string{"ResourceNotFoundException", "NoSuchEntity", "NoSuchBucket", "NoSuchKey", "NotFound"}, Code(err))
}

func AlreadyExists(err error) bool {
	return slices.Contains([]string{"EntityAlreadyExists", "ResourceAlreadyExistsException", "ResourceConflictException", "ConflictException", "BucketAlreadyOwnedByYou"}, Code(err))
}

func IgnoreNotFound(err error) error {
	if IsNotFound(err) {
		return nil
	}
	return err
}
