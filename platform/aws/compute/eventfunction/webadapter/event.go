package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

type event struct {
	RawPath        string            `json:"rawPath"`
	RawQueryString string            `json:"rawQueryString"`
	Cookies        []string          `json:"cookies"`
	Headers        map[string]string `json:"headers"`
	Body           string            `json:"body"`
	IsBase64       bool              `json:"isBase64Encoded"`
	RequestContext struct {
		HTTP struct {
			Method string `json:"method"`
		} `json:"http"`
	} `json:"requestContext"`
}

func requestFromEvent(ctx context.Context, payload []byte, address string) (*http.Request, error) {
	var e event
	if err := json.Unmarshal(payload, &e); err != nil || e.RequestContext.HTTP.Method == "" {
		return nil, fmt.Errorf("the event is not an HTTP request")
	}

	body := []byte(e.Body)
	if e.IsBase64 {
		decoded, err := base64.StdEncoding.DecodeString(e.Body)
		if err != nil {
			return nil, fmt.Errorf("the request body is not base64: %w", err)
		}
		body = decoded
	}

	request, err := http.NewRequestWithContext(ctx, e.RequestContext.HTTP.Method, "http://"+address, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	path, err := url.PathUnescape(e.RawPath)
	if err != nil {
		path = e.RawPath
	}
	request.URL.Path, request.URL.RawPath, request.URL.RawQuery = path, e.RawPath, e.RawQueryString
	for name, value := range e.Headers {
		request.Header.Set(name, value)
	}
	if len(e.Cookies) > 0 {
		request.Header.Set("Cookie", strings.Join(e.Cookies, "; "))
	}
	if request.Header.Get("User-Agent") == "" {
		request.Header.Set("User-Agent", "")
	}
	request.Host = request.Header.Get("Host")
	return request, nil
}
