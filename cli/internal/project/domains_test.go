package project

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ocelhq/ocel/pkg/failure"
)

func TestReadDomains(t *testing.T) {
	t.Run("an app is served on the domains its config lists", func(t *testing.T) {
		dir := expressApp(t)
		write(t, dir, configFile, `{"domains": ["Example.com", "www.example.com."]}`)

		p, err := Identify(Options{Dir: dir})
		if err != nil {
			t.Fatal(err)
		}
		if got, want := p.Apps[0].Domains, []string{"example.com", "www.example.com"}; !slices.Equal(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})
	t.Run("domains that can't be served are refused", func(t *testing.T) {
		eleven := `"a.example.com", "b.example.com", "c.example.com", "d.example.com", "e.example.com", "f.example.com", "g.example.com", "h.example.com", "i.example.com", "j.example.com", "k.example.com"`
		for name, tc := range map[string]struct{ domains, message string }{
			"a wildcard":          {`["*.example.com"]`, `"*.example.com" is a wildcard, and ocel can't serve one yet`},
			"an address":          {`["https://example.com"]`, `"https://example.com" isn't a domain`},
			"a path":              {`["example.com/shop"]`, `"example.com/shop" isn't a domain`},
			"a port":              {`["example.com:8080"]`, `"example.com:8080" isn't a domain`},
			"a single label":      {`["localhost"]`, `"localhost" isn't a domain`},
			"an empty label":      {`["example..com"]`, `"example..com" isn't a domain`},
			"a label too long":    {`["` + strings.Repeat("a", 64) + `.com"]`, `"` + strings.Repeat("a", 64) + `.com" isn't a domain`},
			"a dash at the start": {`["-shop.example.com"]`, `"-shop.example.com" isn't a domain`},
			"the same one twice":  {`["example.com", "EXAMPLE.com"]`, `"example.com" is listed twice`},
			"more than ten":       {`[` + eleven + `]`, "an app can have up to 10 domains, and this one lists 11"},
		} {
			t.Run(name, func(t *testing.T) {
				dir := expressApp(t)
				write(t, dir, configFile, `{"domains": `+tc.domains+`}`)

				_, err := Identify(Options{Dir: dir})
				var refused *failure.Error
				if !errors.As(err, &refused) || refused.Code != failure.InvalidConfig || refused.Message != tc.message {
					t.Errorf("got %v, want %s (invalid_config)", err, tc.message)
				}
			})
		}
	})
}
