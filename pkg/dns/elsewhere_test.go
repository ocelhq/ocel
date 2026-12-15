package dns

import (
	"testing"

	"github.com/ocelhq/ocel/pkg/progress"
)

func TestElsewhere_Set(t *testing.T) {
	t.Run("asks the user to add the records", func(t *testing.T) {
		var asked []string
		ctx := progress.WithObserver(t.Context(), func(e progress.Event) {
			if e.Kind == progress.Asked {
				asked = append(asked, e.Text)
			}
		})
		host := &Elsewhere{Zone: Zone{Apex: "example.com"}}
		err := host.Set(ctx, "ocel-shop", []Record{
			{Name: "_a1.example.com", Type: "CNAME", Value: "_b2.acm-validations.aws"},
			{Name: "example.com", Type: "CNAME", Value: "d1.cloudfront.net"},
			{Name: "www.example.com", Type: "CNAME", Value: "d1.cloudfront.net"},
		})
		if err != nil {
			t.Fatal(err)
		}
		want := "Add these records to example.com at its DNS host:\n" +
			"CNAME  _a1.example.com  _b2.acm-validations.aws\n" +
			"ALIAS  example.com      d1.cloudfront.net\n" +
			"CNAME  www.example.com  d1.cloudfront.net\n" +
			"For example.com itself, the host has to offer ALIAS, ANAME or CNAME flattening."
		if len(asked) != 1 || asked[0] != want {
			t.Errorf("got %q, want %q", asked, want)
		}
	})
}
