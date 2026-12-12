package netutil

import (
	"net"
	"net/http"

	"mesh/internal/wire"
)

func clientAddressValidAddress(value string) string {
	ip := net.ParseIP(wire.TrimSpace(value))
	if ValidIP(ip) {
		return ip.String()
	}
	return ""
}

func clientAddressLastForwardedFor(values []string) string {
	if len(values) == 0 {
		return ""
	}
	final := values[(int64(len(values)) - 1)]
	var separator = wire.LastIndex(final, ",") + 1
	return clientAddressValidAddress(final[separator:])
}

func clientAddressIsLoopbackHost(host string) bool {
	ip := net.ParseIP(host)
	return AddressClass(networkAddressClassify([]byte(ip))) == AddressClass(1)
}

func ClientAddressFromRequest(request *http.Request) string {
	remote := request.RemoteAddr
	parsed := SplitHostPort(remote)
	host := parsed.Host
	if parsed.Error != nil {
		host = remote
	}
	host = wire.TrimSpace(host)
	if clientAddressIsLoopbackHost(host) {
		headers := request.Header
		cloudflare := clientAddressValidAddress(headers.Get("CF-Connecting-IP"))
		if cloudflare != "" {
			return cloudflare
		}
		forwarded := clientAddressLastForwardedFor(headers.Values("X-Forwarded-For"))
		if forwarded != "" {
			return forwarded
		}
	}
	if host == "" {
		return "unknown"
	}
	return host
}
