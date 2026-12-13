package tracing

import (
	"net/http"
	"net/url"
)

func RoundTrip(request *http.Request) (*http.Response, error) {
	address := url.URL{Scheme: request.URL.Scheme, Host: request.URL.Host, Path: request.URL.Path}
	_, span := Start(request.Context(), request.Method+" "+request.URL.Host, HTTPMethod.String(request.Method), URL.String(address.String()))
	response, err := http.DefaultTransport.RoundTrip(request)
	if err == nil {
		span.SetAttributes(HTTPStatus.Int(response.StatusCode))
	}
	End(span, err)
	return response, err
}
