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

	"github.com/ocelhq/ocel/pkg/failure"
)

const signInHint = "sign in to AWS again, or set AWS_PROFILE to a profile that is signed in"

var (
	badCredentials = []string{"ExpiredToken", "ExpiredTokenException", "InvalidClientTokenId", "UnrecognizedClientException", "InvalidAccessKeyId", "SignatureDoesNotMatch", "AuthFailure"}
	denied         = []string{"AccessDenied", "AccessDeniedException", "UnauthorizedOperation", "Forbidden"}
	busy           = []string{"Throttling", "ThrottlingException", "TooManyRequestsException", "SlowDown", "RequestLimitExceeded", "ResourceConflictException", "ConflictException", "OperationAborted", "ConcurrentModification", "PreconditionFailed"}
	overLimit      = []string{"ServiceQuotaExceededException", "LimitExceeded", "LimitExceededException", "CodeStorageExceededException", "TooManyBuckets", "TooManyDistributions", "TooManyFunctions", "TooManyCachePolicies", "TooManyOriginAccessControls"}
)

func Wrap(err error, format string, args ...any) error {
	var already *failure.Error
	if err == nil || errors.As(err, &already) {
		return err
	}
	doing := "can't " + fmt.Sprintf(format, args...)
	if errors.Is(err, context.Canceled) {
		return fmt.Errorf("%s: %w", doing, err)
	}

	if strings.Contains(err.Error(), "get identity: get credentials") {
		return failure.New(failure.NotSignedIn, "no AWS credentials found").WithHint("run aws configure, or set AWS_PROFILE")
	}

	code, hint := classify(err)
	if code == "" {
		return fmt.Errorf("%s: %w", doing, err)
	}
	return failure.New(code, "%s", doing).WithHint("%s", hint).WithCause(readable(err))
}

func classify(err error) (code failure.Code, hint string) {
	switch given := Code(err); {
	case slices.Contains(badCredentials, given):
		return failure.NotSignedIn, signInHint
	case slices.Contains(denied, given):
		return failure.PermissionMissing, "ask for the permission AWS names above"
	case slices.Contains(busy, given):
		return failure.PlatformBusy, "try again in a minute"
	case slices.Contains(overLimit, given):
		return failure.LimitReached, "raise the limit in the AWS Service Quotas console"
	}

	var response *awshttp.ResponseError
	var network net.Error
	if errors.As(err, &response) && response.HTTPStatusCode() >= 500 || errors.As(err, &network) {
		return failure.PlatformUnavailable, "check https://health.aws.amazon.com and your connection, then try again"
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
	return slices.Contains([]string{"ResourceNotFoundException", "NoSuchEntity", "NoSuchBucket", "NoSuchKey", "NotFound", "NoSuchDistribution", "NoSuchFunctionExists"}, Code(err))
}

func AlreadyExists(err error) bool {
	return slices.Contains([]string{"EntityAlreadyExists", "ResourceAlreadyExistsException", "ResourceConflictException", "ConflictException", "BucketAlreadyOwnedByYou", "FunctionAlreadyExists", "CachePolicyAlreadyExists", "OriginAccessControlAlreadyExists"}, Code(err))
}

func IgnoreNotFound(err error) error {
	if IsNotFound(err) {
		return nil
	}
	return err
}
