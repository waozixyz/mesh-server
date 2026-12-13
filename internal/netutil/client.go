package netutil

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type RequestResult struct {
	Value *http.Request
	Error error
}

type ResponseResult struct {
	Value *http.Response
	Error error
}

func HTTPNewClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, CheckRedirect: sameOriginRedirect}
}

func HTTPNewRequest(ctx context.Context, method string, target string, body io.Reader) RequestResult {
	var result RequestResult
	result.Value, result.Error = http.NewRequestWithContext(ctx, method, target, body)
	return result
}

// Do sends a request only to the configured service or selected peer. The
// request path and query can include values supplied by a remote client.
func (request RequestResult) Do(client *http.Client, endpoint string) ResponseResult {
	if request.Error != nil {
		return ResponseResult{Error: request.Error}
	}
	origin, err := url.Parse(endpoint)
	if err != nil || !matchesOrigin(request.Value, origin) {
		return ResponseResult{Error: errors.New("request does not match the configured HTTP endpoint")}
	}
	var result ResponseResult
	result.Value, result.Error = client.Do(request.Value)
	return result
}

func matchesOrigin(request *http.Request, origin *url.URL) bool {
	if request == nil || request.URL == nil || origin == nil || origin.Hostname() == "" {
		return false
	}
	if origin.Scheme != "http" && origin.Scheme != "https" {
		return false
	}
	if origin.User != nil || request.URL.User != nil || request.URL.Opaque != "" {
		return false
	}
	if request.Host != "" && !strings.EqualFold(request.Host, origin.Host) {
		return false
	}
	return request.URL.Scheme == origin.Scheme && strings.EqualFold(request.URL.Host, origin.Host)
}

func sameOriginRedirect(request *http.Request, previous []*http.Request) error {
	if len(previous) == 0 || !matchesOrigin(request, previous[0].URL) {
		return http.ErrUseLastResponse
	}
	// Supplying CheckRedirect replaces the standard library's ten-hop limit.
	if len(previous) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	return nil
}
