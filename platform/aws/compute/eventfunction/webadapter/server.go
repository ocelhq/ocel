package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	answerMargin     = 500 * time.Millisecond
	preludeSeparator = "\x00\x00\x00\x00\x00\x00\x00\x00"
	emptyBodyFiller  = "\n"
	releaseHeader    = "Ocel-Release"
	secretHeader     = "X-Ocel-Secret"
)

var hopByHopHeaders = []string{"Connection", "Keep-Alive", "Proxy-Connection", "Te", "Trailer", "Transfer-Encoding", "Upgrade"}

type server struct {
	address   string
	release   string
	secret    string
	transport *http.Transport
}

func newServer(address, release, secret string) *server {
	return &server{address: address, release: release, secret: secret, transport: &http.Transport{DisableCompression: true, DisableKeepAlives: true}}
}

func (s *server) answer(ctx context.Context, i *invocation) error {
	appCtx, cancel := context.WithDeadline(ctx, i.deadline.Add(-answerMargin))
	defer cancel()

	response, err := s.ask(appCtx, i.payload)
	if err != nil {
		return errors.Join(err, i.respond(ctx, s.encode(failure(appCtx, err))))
	}
	defer response.Body.Close()
	return i.respond(ctx, s.encode(response))
}

func (s *server) ask(ctx context.Context, payload []byte) (*http.Response, error) {
	request, err := requestFromEvent(ctx, payload, s.address)
	if err != nil {
		return nil, err
	}
	if s.secret != "" && subtle.ConstantTimeCompare([]byte(request.Header.Get(secretHeader)), []byte(s.secret)) == 0 {
		return plainAnswer(http.StatusForbidden, "This app doesn't answer at this address."), nil
	}
	request.Header.Del(secretHeader)
	return s.transport.RoundTrip(request)
}

func failure(ctx context.Context, err error) *http.Response {
	status, message := http.StatusBadGateway, "The app didn't answer this request."
	if ctx.Err() != nil {
		status, message = http.StatusGatewayTimeout, "The app took too long to answer this request."
	}
	return plainAnswer(status, message)
}

func plainAnswer(status int, message string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": {"text/plain; charset=utf-8"}},
		Body:       io.NopCloser(strings.NewReader(message)),
	}
}

func (s *server) encode(response *http.Response) io.Reader {
	for _, name := range append(hopByHopHeaders, strings.Split(response.Header.Get("Connection"), ",")...) {
		response.Header.Del(strings.TrimSpace(name))
	}

	response.Header.Set(releaseHeader, s.release)

	body := bufio.NewReader(response.Body)
	var content io.Reader = body
	if _, err := body.Peek(1); err == io.EOF && neverEndsWhenEmpty(response.StatusCode) {
		response.Header.Del("Content-Length")
		content = strings.NewReader(emptyBodyFiller)
	}

	headers := map[string]string{}
	for name, values := range response.Header {
		if name != "Set-Cookie" {
			headers[name] = strings.Join(values, ", ")
		}
	}
	prelude, err := json.Marshal(struct {
		StatusCode int               `json:"statusCode"`
		Headers    map[string]string `json:"headers"`
		Cookies    []string          `json:"cookies,omitempty"`
	}{response.StatusCode, headers, response.Header["Set-Cookie"]})
	if err != nil {
		panic(fmt.Sprintf("encode response headers: %v", err))
	}
	return io.MultiReader(bytes.NewReader(prelude), strings.NewReader(preludeSeparator), content)
}

func neverEndsWhenEmpty(status int) bool {
	return status != http.StatusNoContent && status != http.StatusNotModified
}
