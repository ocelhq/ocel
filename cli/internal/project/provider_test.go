package project

import "testing"

func TestProviderIDValidate(t *testing.T) {
	for _, id := range Providers() {
		if err := id.Validate(); err != nil {
			t.Errorf("%q: got %v, want nil", id, err)
		}
	}

	err := ProviderID("gcp").Validate()
	want := `unknown provider "gcp" (available: aws)`
	if err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
}
