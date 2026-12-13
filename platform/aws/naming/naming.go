package naming

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"

	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/pkg/version"
)

const (
	maxLength    = 64
	digestLength = 8

	RepositoryTag  = "ocel:repository"
	appTag         = "ocel:app"
	environmentTag = "ocel:environment"
	versionTag     = "ocel:version"

	maxTagValueLength = 256
)

var notTagChars = regexp.MustCompile(`[^\p{L}\p{Z}\p{N}_.:/=+\-@]`)

func Function(app provider.AppID) string {
	return fit(fmt.Sprintf("ocel-%s-%s", app.Name, app.Environment))
}

func Role(app provider.AppID, region string) string {
	return fit(fmt.Sprintf("ocel-%s-%s-%s", app.Name, app.Environment, region))
}

func Bucket(account, region string) string {
	return fmt.Sprintf("ocel-%s-%s", account, region)
}

func Tags(app provider.AppID, repository string) map[string]string {
	return map[string]string{
		appTag:         tagValue(app.Name),
		environmentTag: tagValue(app.Environment),
		RepositoryTag:  tagValue(repository),
		versionTag:     tagValue(version.String()),
	}
}

func BucketTags() map[string]string {
	return map[string]string{versionTag: tagValue(version.String())}
}

func tagValue(value string) string {
	value = notTagChars.ReplaceAllString(value, "_")
	return value[:min(len(value), maxTagValueLength)]
}

func fit(name string) string {
	if len(name) <= maxLength {
		return name
	}
	sum := sha256.Sum256([]byte(name))
	return name[:maxLength-digestLength-1] + "-" + hex.EncodeToString(sum[:])[:digestLength]
}
