package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

const (
	errorTypeHeader = "Lambda-Runtime-Function-Error-Type"
	errorBodyHeader = "Lambda-Runtime-Function-Error-Body"
)

type runtimeAPI struct {
	url    string
	client *http.Client
}

type invocation struct {
	requestID string
	deadline  time.Time
	payload   []byte
	api       *runtimeAPI
}

func newRuntimeAPI(host string) *runtimeAPI {
	return &runtimeAPI{url: "http://" + host + "/2018-06-01/runtime", client: &http.Client{}}
}

func (a *runtimeAPI) next(ctx context.Context) (*invocation, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, a.url+"/invocation/next", nil)
	if err != nil {
		return nil, err
	}
	response, err := a.client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, err
	}
	deadline, err := strconv.ParseInt(response.Header.Get("Lambda-Runtime-Deadline-Ms"), 10, 64)
	if err != nil {
		return nil, fmt.Errorf("the invocation has no deadline: %w", err)
	}
	return &invocation{
		requestID: response.Header.Get("Lambda-Runtime-Aws-Request-Id"),
		deadline:  time.UnixMilli(deadline),
		payload:   payload,
		api:       a,
	}, nil
}

func (a *runtimeAPI) reportStartFailure(failure error) {
	payload, _ := json.Marshal(map[string]string{"errorType": "Ocel.StartFailure", "errorMessage": failure.Error()})
	response, err := a.client.Post(a.url+"/init/error", "application/json", bytes.NewReader(payload))
	if err == nil {
		response.Body.Close()
	}
}

func (i *invocation) respond(ctx context.Context, body io.Reader) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, i.api.url+"/invocation/"+i.requestID+"/response", nil)
	if err != nil {
		return err
	}
	request.Header.Set("Lambda-Runtime-Function-Response-Mode", "streaming")
	request.Header.Set("Content-Type", "application/vnd.awslambda.http-integration-response")
	request.Trailer = http.Header{errorTypeHeader: nil, errorBodyHeader: nil}
	request.Body = &bodyWithErrorTrailer{Reader: body, trailer: request.Trailer}

	response, err := i.api.client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode >= 300 {
		message, _ := io.ReadAll(response.Body)
		return fmt.Errorf("lambda refused the response with %s: %s", response.Status, message)
	}
	return nil
}

type bodyWithErrorTrailer struct {
	io.Reader
	trailer http.Header
}

func (b *bodyWithErrorTrailer) Read(p []byte) (int, error) {
	n, err := b.Reader.Read(p)
	if err != nil && err != io.EOF {
		b.trailer.Set(errorTypeHeader, "Ocel.ResponseCutShort")
		b.trailer.Set(errorBodyHeader, base64.StdEncoding.EncodeToString([]byte(err.Error())))
		err = io.EOF
	}
	return n, err
}

func (b *bodyWithErrorTrailer) Close() error { return nil }
