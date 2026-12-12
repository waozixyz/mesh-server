package transport

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"mesh/internal/netutil"
)

type AddressCase struct {
	Name      string
	Remote    string
	Forwarded string
	Want      string
}

type CapturedAddressCase func(AddressCase, *testing.T)

func rateLimitTestSetRemoteRaw(request *http.Request, value string) {
	request.RemoteAddr = value
}

func rateLimitTestCaptureCaseRaw(callback CapturedAddressCase, value AddressCase) func(*testing.T) {
	return func(t *testing.T) {
		callback(value, t)
	}
}

func rateLimitTestCheckAddress(value AddressCase, test *testing.T) {
	var body io.Reader
	request := httptest.NewRequest("GET", "/healthz", body)
	rateLimitTestSetRemoteRaw(request, value.Remote)
	if value.Forwarded != "" {
		request.Header.Set("X-Forwarded-For", value.Forwarded)
	}
	got := netutil.ClientAddressFromRequest(request)
	if got != value.Want {
		arguments := [4]any{value.Remote, value.Forwarded, got, value.Want}
		test.Fatalf("clientAddressFromRequest(%q, %q) = %q, want %q", arguments[:4:4]...)
	}
}

func rateLimitTestClientAddressForwardedForTrust(test *testing.T) {
	var cases [7]AddressCase
	cases[0] = AddressCase{Name: "loopback trusts proxy header", Remote: "127.0.0.1:8080", Forwarded: "203.0.113.9", Want: "203.0.113.9"}
	cases[1] = AddressCase{Name: "loopback uses the hop its proxy added", Remote: "127.0.0.1:8080", Forwarded: "203.0.113.9, 198.51.100.7", Want: "198.51.100.7"}
	cases[2] = AddressCase{Name: "loopback ignores garbage header", Remote: "127.0.0.1:8080", Forwarded: "not-an-ip", Want: "127.0.0.1"}
	cases[3] = AddressCase{Name: "loopback without header", Remote: "[::1]:9000", Forwarded: "", Want: "::1"}
	cases[4] = AddressCase{Name: "remote peer ignores header", Remote: "203.0.113.50:5555", Forwarded: "198.51.100.7", Want: "203.0.113.50"}
	cases[5] = AddressCase{Name: "no port", Remote: "203.0.113.50", Forwarded: "", Want: "203.0.113.50"}
	cases[6] = AddressCase{Name: "empty address", Remote: "", Forwarded: "", Want: "unknown"}
	for _, value := range cases[:7:7][:] {
		test.Run(value.Name,
			rateLimitTestCaptureCaseRaw(rateLimitTestCheckAddress, value))
	}
}

func TestClientAddressForwardedForTrust(t *testing.T) {
	rateLimitTestClientAddressForwardedForTrust(t)
}

func rateLimitTestRateLimiterWindow(test *testing.T) {
	limiter := NewRateLimiter()
	hour := time.Hour
	for index := int64(0); index <= 2; index++ {
		if !RateLimitAllow(limiter, "bucket", 3, hour) {
			arguments := [1]any{index + 1}
			test.Fatalf("request %d denied inside limit", arguments[:1:1]...)
		}
	}
	if RateLimitAllow(limiter, "bucket", 3, hour) {
		test.Fatal("4th request allowed past limit")
	}
	if !RateLimitAllow(limiter, "other-bucket", 3, hour) {
		test.Fatal("unrelated bucket denied")
	}
	if !RateLimitAllow(limiter, "", 3, hour) || !RateLimitAllow(limiter, "bucket", 0, hour) {
		test.Fatal("degenerate parameters should bypass limiting")
	}
}

func TestRateLimiterWindow(t *testing.T) {
	rateLimitTestRateLimiterWindow(t)
}
