package netutil

import (
	"context"
	"io"
	"net/http"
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
	return &http.Client{Timeout: timeout}
}

func HTTPNewRequest(ctx context.Context, method string, target string, body io.Reader) RequestResult {
	var result RequestResult
	result.Value, result.Error = http.NewRequestWithContext(ctx, method, target, body)
	return result
}

func HTTPDo(client *http.Client, request *http.Request) ResponseResult {
	var result ResponseResult
	result.Value, result.Error = client.Do(request)
	return result
}
