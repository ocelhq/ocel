package eventfunction

import (
	"encoding/base64"
	"testing"
)

func TestLastRunOfTheApp(t *testing.T) {
	t.Run("drops platform lines and earlier runs", func(t *testing.T) {
		log := "INIT_START Runtime\nError: boom\nINIT_REPORT Phase: init\nError: boom\n\nat app.js\nINIT_REPORT Phase: invoke\nSTART RequestId: 1\nEND RequestId: 1\nREPORT RequestId: 1\n"
		if got, want := lastRunOfTheApp(base64.StdEncoding.EncodeToString([]byte(log))), "Error: boom\nat app.js"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})
}
