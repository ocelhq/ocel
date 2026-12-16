package compute

import (
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/provider"
)

const (
	kilobyte = 1 << 10

	bytesForOcelsOwn = 512
)

var (
	acceptedName     = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]+$`)
	reservedPrefixes = []string{"AWS_LAMBDA_", "LAMBDA_", "OCEL_"}
	reservedNames    = []string{
		"AWS_ACCESS_KEY", "AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SECRET_KEY", "AWS_SECURITY_TOKEN", "AWS_SESSION_TOKEN",
		"AWS_DEFAULT_REGION", "AWS_REGION", "AWS_EXECUTION_ENV",
	}
)

func (p Package) Variables(own map[string]string) map[string]string {
	variables := map[string]string{}
	maps.Copy(variables, p.Build.Variables)
	maps.Copy(variables, p.Environment)
	maps.Copy(variables, own)
	variables["NODE_ENV"] = "production"
	return variables
}

func CheckVariables(build provider.Build, maxKilobytes int) error {
	var refused []string
	for _, name := range slices.Sorted(maps.Keys(build.Variables)) {
		if !acceptedName.MatchString(name) || isReserved(name) {
			refused = append(refused, name)
		}
	}
	if len(refused) > 0 {
		return failure.New(failure.VariablesRefused, "%s can't set %s on AWS", build.App, strings.Join(refused, ", ")).
			WithHint("Rename or remove these variables in .env.production. AWS reserves its credentials and region. Start names with a letter followed by letters, digits or underscores.")
	}

	raw, err := json.Marshal(build.Variables)
	if err != nil {
		return err
	}
	if size := len(raw) + bytesForOcelsOwn; size > maxKilobytes*kilobyte {
		return failure.New(failure.VariablesRefused, "the variables of %s take %.1f KB, and its Lambda function takes at most %d KB", build.App, float64(size)/kilobyte, maxKilobytes).
			WithHint("shorten or remove some in the app's .env.production file")
	}
	return nil
}

func isReserved(name string) bool {
	return slices.Contains(reservedNames, name) || slices.ContainsFunc(reservedPrefixes, func(prefix string) bool { return strings.HasPrefix(name, prefix) })
}
