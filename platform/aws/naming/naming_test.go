package naming

import (
	"regexp"
	"strings"
	"testing"

	"github.com/ocelhq/ocel/pkg/provider"
)

func TestNamesAreReadable(t *testing.T) {
	app := provider.AppID{Name: "web", Environment: "production"}
	for got, want := range map[string]string{
		Function(app):                       "ocel-web-production",
		Role(app, "us-east-1"):              "ocel-web-production-us-east-1",
		Bucket("123456789012", "us-east-1"): "ocel-123456789012-us-east-1",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestLongNamesFitAndStayApart(t *testing.T) {
	long := strings.Repeat("a", 70)
	one := Function(provider.AppID{Name: long + "1", Environment: "production"})
	other := Function(provider.AppID{Name: long + "2", Environment: "production"})
	if len(one) != maxLength || one == other {
		t.Errorf("got %q and %q", one, other)
	}
}

func TestTagsHoldOnlyWhatAWSAccepts(t *testing.T) {
	accepted := regexp.MustCompile(`^[\p{L}\p{Z}\p{N}_.:/=+\-@]{1,256}$`)
	for _, tags := range []map[string]string{BucketTags(), Tags(provider.AppID{Name: "web", Environment: "production"}, "github.com/acme/(web)")} {
		if tags["ocel:version"] == "" {
			t.Errorf("%v does not say which ocel wrote it", tags)
		}
		for key, value := range tags {
			if !accepted.MatchString(value) {
				t.Errorf("%s = %q", key, value)
			}
		}
	}
}
