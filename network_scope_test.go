package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type TestServer = httptest.Server

func networkScopeTestServerURL(Server *TestServer) string {
	return Server.URL
}

func networkScopeTestGet(test *Test, client *Client, target string) ResponseResult {
	var body Reader
	request := httpNewRequest(contextBackground(), "GET", target, body)
	if request.Error != nil {

		arguments := [1]any{request.Error}

		testingTestFatalf(test, "build request: %v", arguments[:1:1])
	}
	response := httpDo(client, request.Value)
	if response.Error == nil {
		ioClose(httpResponseBody(response.Value))
	}
	return response
}

func networkScopeTestScopedNetworkTransport(test *Test) {
	server := httptest.NewServer(http.RedirectHandler("/next", http.StatusTemporaryRedirect))
	defer server.Close()
	client := networkScopeClient(NetworkScope{LANOnly: true}, Duration(2000000000))
	local := networkScopeTestGet(test, client, networkScopeTestServerURL(server))

	if local.Error != nil ||

		httpStatusCode(local.Value) != 307 {

		arguments := [2]any{local.Value, local.Error}

		testingTestFatalf(test, "loopback redirect: response %v, error %v", arguments[:2:2])
	}
	outside := networkScopeTestGet(test, client, "http://[::]:1/")

	if outside.Error == nil ||

		!strings.Contains(errorsMessage(outside.Error), "peer is outside the node LAN") {

		arguments := [1]any{outside.Error}

		testingTestFatalf(test, "unspecified IPv6 address must be rejected by LAN policy, got %v", arguments[:1:1])
	}
}

func TestScopedNetworkTransport(export_arg_0 *testing.T) {
	networkScopeTestScopedNetworkTransport(export_arg_0)
}
