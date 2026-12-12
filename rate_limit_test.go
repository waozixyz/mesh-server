package main

import (
	"net/http/httptest"
	"testing"
)

type AddressCase struct {
	Name      string
	Remote    string
	Forwarded string
	Want      string
}

type CapturedAddressCase func(AddressCase, *Test)

func rateLimitTestSetRemoteRaw(Request *Request, Value string) {
	Request.RemoteAddr = Value
}

func rateLimitTestHeaderRaw(Request *Request) HttpHeader {
	return Request.Header
}

func rateLimitTestCaptureCaseRaw(Callback CapturedAddressCase, Value AddressCase) TestCase {
	return func(argument0 *Test) {
		Callback(Value, argument0)
	}
}

func rateLimitTestCheckAddress(value AddressCase, test *Test) {
	var body Reader
	request := httptest.NewRequest("GET", "/healthz", body)
	rateLimitTestSetRemoteRaw(request, value.Remote)
	if value.Forwarded != "" {
		rateLimitTestHeaderRaw(request).Set("X-Forwarded-For", value.Forwarded)
	}
	got := clientAddressFromRequest(request)
	if got != value.Want {
		arguments := [4]any{value.Remote, value.Forwarded, got, value.Want}
		testingTestFatalf(test, "clientAddressFromRequest(%q, %q) = %q, want %q", arguments[:4:4])
	}
}

func rateLimitTestClientAddressForwardedForTrust(test *Test) {
	var value_0 [7]AddressCase
	value_0[0] = AddressCase{Name: "loopback trusts proxy header", Remote: "127.0.0.1:8080", Forwarded: "203.0.113.9", Want: "203.0.113.9"}
	value_0[1] = AddressCase{Name: "loopback uses the hop its proxy added", Remote: "127.0.0.1:8080", Forwarded: "203.0.113.9, 198.51.100.7", Want: "198.51.100.7"}
	value_0[2] = AddressCase{Name: "loopback ignores garbage header", Remote: "127.0.0.1:8080", Forwarded: "not-an-ip", Want: "127.0.0.1"}
	value_0[3] = AddressCase{Name: "loopback without header", Remote: "[::1]:9000", Forwarded: "", Want: "::1"}
	value_0[4] = AddressCase{Name: "remote peer ignores header", Remote: "203.0.113.50:5555", Forwarded: "198.51.100.7", Want: "203.0.113.50"}
	value_0[5] = AddressCase{Name: "no port", Remote: "203.0.113.50", Forwarded: "", Want: "203.0.113.50"}
	value_0[6] = AddressCase{Name: "empty address", Remote: "", Forwarded: "", Want: "unknown"}
	cases := value_0
	{
		value_8 := cases[:7:7][:]
		loop_view_1 := value_8[:len(value_8):len(value_8)]
		loop_count_1 := int64(len(loop_view_1))
		var loop_cursor_1 int64 = 0
		for loop_cursor_1 < loop_count_1 {
			loop_index_1 := loop_cursor_1
			value := loop_view_1[loop_index_1]
			testingTestRun(test,
				value.Name,
				rateLimitTestCaptureCaseRaw(rateLimitTestCheckAddress, value))
			loop_cursor_1++
		}
	}
}

func TestClientAddressForwardedForTrust(export_arg_0 *testing.T) {
	rateLimitTestClientAddressForwardedForTrust(export_arg_0)
}

func rateLimitTestRateLimiterWindow(test *Test) {
	limiter := rateLimitNew()
	hour := Duration(3600000000000)
	for index := int64(0); index <= 2; index++ {
		if !rateLimitAllow(limiter, "bucket", 3, hour) {
			arguments := [1]any{index + 1}
			testingTestFatalf(test, "request %d denied inside limit", arguments[:1:1])
		}
	}
	if rateLimitAllow(limiter, "bucket", 3, hour) {
		testingTestFatal(test, "4th request allowed past limit")
	}
	if !rateLimitAllow(limiter, "other-bucket", 3, hour) {
		testingTestFatal(test, "unrelated bucket denied")
	}
	if !rateLimitAllow(limiter, "", 3, hour) || !rateLimitAllow(limiter, "bucket", 0, hour) {
		testingTestFatal(test, "degenerate parameters should bypass limiting")
	}
}

func TestRateLimiterWindow(export_arg_0 *testing.T) {
	rateLimitTestRateLimiterWindow(export_arg_0)
}
