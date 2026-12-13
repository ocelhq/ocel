package webfunction

import "testing"

func TestAppLineKeepsOnlyWhatTheAppWrote(t *testing.T) {
	for line, want := range map[string]string{
		`{"level":"ERROR","message":{"errorType":"Error","stackTrace":["Error: boom","    at app.js:1"]}}`: "Error: boom\n    at app.js:1",
		"Error: boom\n": "Error: boom",
		`{"level":"ERROR","message":"could not load customer code: boom"}`: "could not load customer code: boom",
		`{"level":"INFO","type":"platform.initStart","record":{}}`:         "",
		`{"order":7}`: `{"order":7}`,
	} {
		if got := appLine(line); got != want {
			t.Errorf("appLine(%q) = %q, want %q", line, got, want)
		}
	}
}

func TestAppFailedCoversThrowingAndExiting(t *testing.T) {
	for errorType, want := range map[string]bool{"Application.InitCodeError": true, "Runtime.ExitError": true, "Service.Throttled": false, "": false} {
		if got := appFailed(errorType); got != want {
			t.Errorf("appFailed(%q) = %v", errorType, got)
		}
	}
}
