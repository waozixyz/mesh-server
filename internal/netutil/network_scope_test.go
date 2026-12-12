package netutil

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type TestServer = httptest.Server

func testGet(test *testing.T, client *http.Client, target string) ResponseResult {
	var body io.Reader
	request := HTTPNewRequest(context.Background(), "GET", target, body)
	if request.Error != nil {

		arguments := [1]any{request.Error}

		test.Fatalf("build request: %v", arguments[:1:1]...)
	}
	response := HTTPDo(client, request.Value)
	if response.Error == nil {
		_ = response.Value.Body.Close()
	}
	return response
}

func testScopedNetworkTransport(test *testing.T) {
	server := httptest.NewServer(http.RedirectHandler("/next", http.StatusTemporaryRedirect))
	defer server.Close()
	client := Client(NetworkScope{LANOnly: true}, 2*time.Second)
	local := testGet(test, client, server.URL)

	if local.Error != nil ||

		local.Value.StatusCode != 307 {

		arguments := [2]any{local.Value, local.Error}

		test.Fatalf("loopback redirect: response %v, error %v", arguments[:2:2]...)
	}
	outside := testGet(test, client, "http://[::]:1/")

	if outside.Error == nil ||

		!strings.Contains(outside.Error.Error(), "peer is outside the node LAN") {

		arguments := [1]any{outside.Error}

		test.Fatalf("unspecified IPv6 address must be rejected by LAN policy, got %v", arguments[:1:1]...)
	}
}

func TestScopedNetworkTransport(t *testing.T) {
	testScopedNetworkTransport(t)
}
