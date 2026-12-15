package compute

import (
	"errors"
	"strings"
	"testing"

	"github.com/ocelhq/ocel/pkg/failure"
	"github.com/ocelhq/ocel/pkg/provider"
)

func TestCheckVariables(t *testing.T) {
	for name, tc := range map[string]struct {
		variables map[string]string
		want      string
	}{
		"none":              {},
		"ordinary names":    {variables: map[string]string{"DATABASE_URL": "x", "apiKey2": "", "AWS_BUCKET": "x"}},
		"reserved names":    {variables: map[string]string{"AWS_REGION": "x", "AWS_LAMBDA_EXEC_WRAPPER": "x", "OCEL_BUCKET": "x", "FINE": "x"}, want: `app "web" can't set AWS_LAMBDA_EXEC_WRAPPER, AWS_REGION, OCEL_BUCKET on AWS`},
		"names AWS refuses": {variables: map[string]string{"_PRIVATE": "x", "A": "x", "with.dot": "x"}, want: `app "web" can't set A, _PRIVATE, with.dot on AWS`},
		"large values":      {variables: map[string]string{"KEY": strings.Repeat("secret", 700)}, want: `the variables of app "web" take 4.6 KB, and its Lambda function takes at most 4 KB`},
	} {
		t.Run(name, func(t *testing.T) {
			err := CheckVariables(provider.Build{App: provider.AppID{Name: "web"}, Variables: tc.variables}, 4)
			if tc.want == "" {
				if err != nil {
					t.Error(err)
				}
				return
			}
			var refusal *failure.Error
			if !errors.As(err, &refusal) || refusal.Code != failure.VariablesRefused || refusal.Message != tc.want {
				t.Errorf("got %v, want %q", err, tc.want)
			}
		})
	}
}

func TestPackage_Variables(t *testing.T) {
	t.Run("an app's variables never replace Ocel's own", func(t *testing.T) {
		p := Package{
			Build:       provider.Build{Variables: map[string]string{"NODE_ENV": "development", "OCEL_BUCKET": "theirs", "WRAPPER": "theirs", "GREETING": "hello"}},
			Environment: map[string]string{"OCEL_BUCKET": "ours"},
		}
		got := p.Variables(map[string]string{"WRAPPER": "ours"})
		for name, want := range map[string]string{"NODE_ENV": "production", "OCEL_BUCKET": "ours", "WRAPPER": "ours", "GREETING": "hello"} {
			if got[name] != want {
				t.Errorf("%s is %q, want %q", name, got[name], want)
			}
		}
	})
}
