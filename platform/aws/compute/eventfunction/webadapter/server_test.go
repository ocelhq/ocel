package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

type reply struct {
	StatusCode int
	Headers    map[string]string
	Cookies    []string
	Body       string
	Trailer    http.Header
}

func invoke(t *testing.T, app http.Handler, payload string, timeout time.Duration) reply {
	t.Helper()
	return invokeBehind(t, "", app, payload, timeout)
}

func invokeBehind(t *testing.T, secret string, app http.Handler, payload string, timeout time.Duration) reply {
	t.Helper()
	var got reply
	lambda := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/next") {
			w.Header().Set("Lambda-Runtime-Aws-Request-Id", "id")
			w.Header().Set("Lambda-Runtime-Deadline-Ms", fmt.Sprint(time.Now().Add(timeout).UnixMilli()))
			io.WriteString(w, payload)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		prelude, body, _ := bytes.Cut(raw, []byte(preludeSeparator))
		if err := json.Unmarshal(prelude, &got); err != nil {
			t.Errorf("prelude %q: %v", prelude, err)
		}
		got.Body, got.Trailer = string(body), r.Trailer
		w.WriteHeader(http.StatusAccepted)
	}))
	defer lambda.Close()
	upstream := httptest.NewServer(app)
	defer upstream.Close()

	i, err := newRuntimeAPI(strings.TrimPrefix(lambda.URL, "http://")).next(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := newServer(strings.TrimPrefix(upstream.URL, "http://"), "7", secret).answer(context.Background(), i); err != nil {
		t.Log(err)
	}
	return got
}

const getRoot = `{"rawPath": "/", "requestContext": {"http": {"method": "GET"}}}`

func TestServer_answer(t *testing.T) {
	t.Run("the app sees the request as it was sent", func(t *testing.T) {
		var method, uri, host, cookie, body string
		invoke(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, _ := io.ReadAll(r.Body)
			method, uri, host, cookie, body = r.Method, r.RequestURI, r.Host, r.Header.Get("Cookie"), string(raw)
		}), `{"rawPath": "/a%2Fb/c%20d", "rawQueryString": "q=1&q=2&empty=", "cookies": ["a=1", "b=2"], "headers": {"host": "api.example.com"},
		"body": "aGVsbG8=", "isBase64Encoded": true, "requestContext": {"http": {"method": "POST"}}}`, time.Minute)

		got := []string{method, uri, host, cookie, body}
		want := []string{"POST", "/a%2Fb/c%20d?q=1&q=2&empty=", "api.example.com", "a=1; b=2", "hello"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	})
	t.Run("the response keeps its status, headers and cookies", func(t *testing.T) {
		got := invoke(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header()["Set-Cookie"] = []string{"a=1", "b=2"}
			w.Header()["Vary"] = []string{"Accept", "Origin"}
			w.WriteHeader(http.StatusTeapot)
			io.WriteString(w, "hello")
		}), getRoot, time.Minute)

		if got.StatusCode != http.StatusTeapot || got.Body != "hello" || got.Headers["Vary"] != "Accept, Origin" || got.Headers[releaseHeader] != "7" {
			t.Errorf("got %+v", got)
		}
		if !reflect.DeepEqual(got.Cookies, []string{"a=1", "b=2"}) {
			t.Errorf("cookies = %q", got.Cookies)
		}
		if _, ok := got.Headers["Connection"]; ok {
			t.Error("a header for the local connection reached the client")
		}
	})
	t.Run("an empty response is filled so Lambda ends it", func(t *testing.T) {
		for status, want := range map[int]string{http.StatusFound: emptyBodyFiller, http.StatusOK: emptyBodyFiller, http.StatusNoContent: "", http.StatusNotModified: ""} {
			got := invoke(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status) }), getRoot, time.Minute)
			if got.StatusCode != status || got.Body != want || got.Headers["Content-Length"] != "" {
				t.Errorf("status %d: got %+v, want body %q", status, got, want)
			}
		}
	})
	t.Run("an app that misses the deadline answers 504", func(t *testing.T) {
		stop := make(chan struct{})
		defer close(stop)
		got := invoke(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-stop:
			}
		}), getRoot, answerMargin+50*time.Millisecond)
		if got.StatusCode != http.StatusGatewayTimeout {
			t.Errorf("got %+v", got)
		}
	})
	t.Run("a response cut short is reported to Lambda", func(t *testing.T) {
		got := invoke(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "100")
			io.WriteString(w, "half")
			http.NewResponseController(w).Flush()
			panic(http.ErrAbortHandler)
		}), getRoot, time.Minute)
		if got.Trailer.Get(errorTypeHeader) != "Ocel.ResponseCutShort" {
			t.Errorf("got %+v", got)
		}
	})
	t.Run("only the edge is answered", func(t *testing.T) {
		asked := 0
		app := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			asked++
			if r.Header.Get(secretHeader) != "" {
				t.Error("the app was told the secret")
			}
		})
		for sent, want := range map[string]int{"": http.StatusForbidden, "wrong": http.StatusForbidden, "right": http.StatusOK} {
			payload := fmt.Sprintf(`{"rawPath": "/", "headers": {"x-ocel-secret": %q}, "requestContext": {"http": {"method": "GET"}}}`, sent)
			if got := invokeBehind(t, "right", app, payload, time.Minute); got.StatusCode != want {
				t.Errorf("secret %q: status %d, want %d", sent, got.StatusCode, want)
			}
		}
		if asked != 1 {
			t.Errorf("the app was asked %d times, want 1", asked)
		}
	})
}
