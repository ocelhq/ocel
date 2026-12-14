package naming

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	pathpkg "path"
	"regexp"
	"slices"
	"strings"

	"github.com/ocelhq/ocel/pkg/provider"
	"github.com/ocelhq/ocel/pkg/version"
)

const (
	maxLength    = 64
	digestLength = 8

	projectTag     = "ocel:project"
	environmentTag = "ocel:environment"
	appTag         = "ocel:app"
	repositoryTag  = "ocel:repository"
	directoryTag   = "ocel:directory"
	versionTag     = "ocel:version"

	maxTagValueLength = 256
)

var (
	notTagChars = regexp.MustCompile(`[^\p{L}\p{Z}\p{N}_.:/=+\-@]`)
	mustEscape  = regexp.MustCompile(`[^\p{L}\p{Z}\p{N}_.:/=\-@]`)
	escaped     = regexp.MustCompile(`\+[0-9a-f]+\+`)
)

func Function(app provider.AppID) string {
	name := fmt.Sprintf("ocel-%s-%s-%s", app.Project.Name, app.Project.Environment, app.Name)
	if isAmbiguous(app) {
		return shorten(name, strings.Join(nameParts(app), "/"))
	}
	return shortenIfTooLong(name)
}

func isAmbiguous(app provider.AppID) bool {
	words := strings.Split(app.Project.Name+"-"+app.Name, "-")
	return slices.Contains(words, app.Project.Environment)
}

func Role(app provider.AppID, region string) string { return withRegion(app, region) }

func Edge(app provider.AppID, region string) string { return withRegion(app, region) }

func withRegion(app provider.AppID, region string) string {
	return shortenIfTooLong(Function(app) + "-" + region)
}

func RolesPath(project provider.ProjectID, region string) string {
	return fmt.Sprintf("/ocel/%s/%s/%s/", region, project.Name, project.Environment)
}

func RolePath(app provider.AppID, region string) string {
	return RolesPath(app.Project, region) + app.Name + "/"
}

func AppOfRole(project provider.ProjectID, path string) provider.AppID {
	return provider.AppID{Project: project, Name: pathpkg.Base(path)}
}

func UploadPrefix(app provider.AppID) string {
	return strings.Join(nameParts(app), "/") + "/"
}

func ReleasesPrefix(app provider.AppID) string { return UploadPrefix(app) + "releases/" }

func SharedFilesPrefix(app provider.AppID) string { return UploadPrefix(app) + "shared/" }

func nameParts(app provider.AppID) []string {
	return []string{app.Project.Name, app.Project.Environment, app.Name}
}

func Bucket(account, region string) string {
	return fmt.Sprintf("ocel-%s-%s", account, region)
}

func Tags(app provider.AppID, repository provider.Repository) map[string]string {
	return map[string]string{
		projectTag:     tagValue(app.Project.Name),
		environmentTag: tagValue(app.Project.Environment),
		appTag:         tagValue(app.Name),
		repositoryTag:  escape(repository.Name),
		directoryTag:   escape(repository.Directory),
		versionTag:     tagValue(version.String()),
	}
}

func RepositoryIn(tags map[string]string) provider.Repository {
	return provider.Repository{Name: unescape(tags[repositoryTag]), Directory: unescape(tags[directoryTag])}
}

func BucketTags() map[string]string {
	return map[string]string{versionTag: tagValue(version.String())}
}

func tagValue(value string) string {
	return truncate(notTagChars.ReplaceAllString(value, "_"))
}

func escape(value string) string {
	return truncate(mustEscape.ReplaceAllStringFunc(value, func(refused string) string {
		return fmt.Sprintf("+%x+", refused)
	}))
}

func truncate(value string) string { return value[:min(len(value), maxTagValueLength)] }

func unescape(value string) string {
	return escaped.ReplaceAllStringFunc(value, func(found string) string {
		raw, err := hex.DecodeString(strings.Trim(found, "+"))
		if err != nil {
			return found
		}
		return string(raw)
	})
}

func shortenIfTooLong(name string) string {
	if len(name) <= maxLength {
		return name
	}
	return shorten(name, name)
}

func shorten(name, whole string) string {
	sum := sha256.Sum256([]byte(whole))
	return name[:min(len(name), maxLength-digestLength-1)] + "-" + hex.EncodeToString(sum[:])[:digestLength]
}
