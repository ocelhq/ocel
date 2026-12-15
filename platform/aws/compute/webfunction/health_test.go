package webfunction

import (
	"net/http"
	"testing"
)

func TestAppLine(t *testing.T) {
	t.Run("keeps only what the app wrote", func(t *testing.T) {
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
	})
}

func TestAppFailed(t *testing.T) {
	t.Run("covers throwing and exiting", func(t *testing.T) {
		for errorType, want := range map[string]bool{"Application.InitCodeError": true, "Runtime.ExitError": true, "Service.Throttled": false, "": false} {
			if got := appFailed(errorType); got != want {
				t.Errorf("appFailed(%q) = %v", errorType, got)
			}
		}
	})
}

func TestAppAnswered(t *testing.T) {
	t.Run("tells the app's own forbidden from AWS's", func(t *testing.T) {
		stream := http.Header{logStreamHeader: {"2026/12/14/[rev-1]abc"}}
		for name, c := range map[string]struct {
			status int
			header http.Header
			want   bool
		}{
			"the app's page":        {http.StatusOK, stream, true},
			"the app's error":       {http.StatusInternalServerError, stream, true},
			"the app's forbidden":   {http.StatusForbidden, stream, true},
			"AWS's forbidden":       {http.StatusForbidden, http.Header{}, false},
			"a failure AWS names":   {http.StatusBadGateway, http.Header{errorTypeHeader: {"Service.Throttled"}}, false},
			"an app that can't run": {http.StatusBadGateway, http.Header{errorTypeHeader: {"Runtime.ExitError"}, logStreamHeader: stream[logStreamHeader]}, false},
		} {
			if got := appAnswered(&http.Response{StatusCode: c.status, Header: c.header}); got != c.want {
				t.Errorf("%s: appAnswered = %v, want %v", name, got, c.want)
			}
		}
	})
}
