package main

import "net/http"

type Request = http.Request

type Header = http.Header

type ResponseWriter = http.ResponseWriter

type Client = http.Client

type Response = http.Response

type RequestResult struct {
	Value *Request
	Error Error
}

type ResponseResult struct {
	Value *Response
	Error Error
}

func httpRemoteAddressRaw(Request *Request) string {
	return Request.RemoteAddr
}

func httpHeadersRaw(Request *Request) Header {
	return Request.Header
}

func httpMethodRaw(Request *Request) string {
	return Request.Method
}

func httpURLRaw(Request *Request) *URL {
	return Request.URL
}

func httpBodyRaw(Request *Request) ReadCloser {
	return Request.Body
}

func httpSetTimeoutRaw(Client *Client, Timeout Duration) {
	Client.Timeout = Timeout
}

func httpTimeoutRaw(Client *Client) Duration {
	return Client.Timeout
}

func httpNewRequestRaw(Context Context, Method string, Target string, Body Reader) RequestResult {
	var result RequestResult
	result.Value, result.Error = http.NewRequestWithContext(Context, Method, Target, Body)
	return result
}

func httpDoRaw(Client *Client, Request *Request) ResponseResult {
	var result ResponseResult
	result.Value, result.Error = Client.Do(Request)
	return result
}

func httpResponseBodyRaw(Response *Response) ReadCloser {
	return Response.Body
}

func httpStatusRaw(Response *Response) string {
	return Response.Status
}

func httpStatusCodeRaw(Response *Response) int {
	return Response.StatusCode
}

func httpRemoteAddress(request *Request) string {
	return httpRemoteAddressRaw(request)
}

func httpHeaders(request *Request) Header {
	return httpHeadersRaw(request)
}

func httpMethod(request *Request) string {
	return httpMethodRaw(request)
}

func httpRequestURL(request *Request) *URL {
	return httpURLRaw(request)
}

func httpBody(request *Request) ReadCloser {
	return httpBodyRaw(request)
}

func httpContext(request *Request) Context {
	return request.Context()
}

func httpMaxBytesReader(writer ResponseWriter, reader ReadCloser, limit int64) ReadCloser {
	return http.MaxBytesReader(writer, reader, int64(limit))
}

func httpWriteHeader(writer ResponseWriter, status int) {
	writer.WriteHeader(int(status))
}

func httpHeaderValue(header Header, name string) string {
	return header.Get(name)
}

func httpResponseHeaders(writer ResponseWriter) Header {
	return writer.Header()
}

func httpSetHeader(header Header, name string, value string) {
	header.Set(name, value)
}

func httpNewClient(timeout Duration) *Client {
	client := new(Client)
	httpSetTimeoutRaw(client, timeout)
	return client
}

func httpClientTimeout(client *Client) Duration {
	return httpTimeoutRaw(client)
}

func httpNewRequest(context Context, method string, target string, body Reader) RequestResult {
	return httpNewRequestRaw(context, method, target, body)
}

func httpDo(client *Client, request *Request) ResponseResult {
	return httpDoRaw(client, request)
}

func httpResponseBody(response *Response) ReadCloser {
	return httpResponseBodyRaw(response)
}

func httpStatus(response *Response) string {
	return httpStatusRaw(response)
}

func httpStatusCode(response *Response) int {
	return httpStatusCodeRaw(response)
}
