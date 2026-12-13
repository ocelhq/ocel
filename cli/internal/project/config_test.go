package project

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveProviderSources(t *testing.T) {
	const aws = `{"provider": {"aws": {"region": "eu-west-1"}}}`
	const gcp = `{"provider": {"gcp": {"project": "x"}}}`
	for name, tc := range map[string]struct {
		config, flag, id, options string
		fails                     bool
	}{
		"neither":                        {fails: true},
		"flag only":                      {flag: "aws", id: "aws"},
		"config only":                    {config: aws, id: "aws", options: `{"region": "eu-west-1"}`},
		"config names it alone":          {config: `{"provider": "aws"}`, id: "aws"},
		"config with two providers":      {config: `{"provider": {"aws": {}, "gcp": {}}}`, fails: true},
		"config with a numeric provider": {config: `{"provider": 1}`, fails: true},
		"flag agrees with config":        {config: aws, flag: "aws", id: "aws", options: `{"region": "eu-west-1"}`},
		"flag overrides config":          {config: gcp, flag: "aws", id: "aws"},
		"config without a provider":      {config: `{}`, fails: true},
		"config with an unknown one":     {config: gcp, fails: true},
		"config with an empty provider":  {config: `{"provider": {}}`, fails: true},
		"broken config despite the flag": {config: `{`, flag: "aws", fails: true},
	} {
		t.Run(name, func(t *testing.T) {
			dir := expressApp(t)
			if tc.config != "" {
				if err := os.WriteFile(filepath.Join(dir, configFile), []byte(tc.config), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			p, err := Resolve(ResolveOptions{Dir: dir, Provider: ProviderID(tc.flag)})
			if (err != nil) != tc.fails {
				t.Fatalf("err = %v, want failure %v", err, tc.fails)
			}
			if tc.fails {
				return
			}
			got := p.Provider
			if string(got.ID) != tc.id || string(got.Options) != tc.options {
				t.Errorf("got %s %s, want %s %s", got.ID, got.Options, tc.id, tc.options)
			}
		})
	}
}
