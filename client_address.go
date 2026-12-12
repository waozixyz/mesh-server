package main

func clientAddressValidAddress(value string) string {
	ip := netParseIP(wireTextTrimSpace(value))
	if netValidIP(ip) {
		return netFormatIP(ip)
	}
	return ""
}

func clientAddressLastForwardedFor(values []string) string {
	if len(values) == 0 {
		return ""
	}
	final := values[(int64(len(values)) - 1)]
	value_0 := final
	var value_1 = textToolsTextFindLast(final, ",") + 1
	return clientAddressValidAddress(value_0[value_1:])
}

func clientAddressIsLoopbackHost(host string) bool {
	ip := netParseIP(host)
	return AddressClass(networkAddressClassify([]byte(ip))) == AddressClass(1)
}

func clientAddressFromRequest(request *Request) string {
	remote := httpRemoteAddress(request)
	parsed := netSplitHostPort(remote)
	host := parsed.Host
	if parsed.Error != nil {
		host = remote
	}
	host = wireTextTrimSpace(host)
	if clientAddressIsLoopbackHost(host) {
		headers := httpHeaders(request)
		cloudflare := clientAddressValidAddress(httpHeaderValue(headers, "CF-Connecting-IP"))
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
