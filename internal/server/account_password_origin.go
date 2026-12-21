package server

import (
	"net"
	"net/http"
	"net/url"
	"strings"

	"mesh/internal/netutil"
	"mesh/internal/settings"
)

// accountPasswordNormalizeOrigin returns scheme://host[:port] in lowercase,
// without a default port, or "" for anything that is not a bare web origin.
func accountPasswordNormalizeOrigin(value string) string {
	parsed, err := url.Parse(value)
	if err != nil {
		return ""
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return ""
	}
	if parsed.Opaque != "" || parsed.User != nil || parsed.Path != "" {
		return ""
	}
	if parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return ""
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "" {
		return ""
	}
	port := parsed.Port()
	if scheme == "http" && port == "80" {
		port = ""
	}
	if scheme == "https" && port == "443" {
		port = ""
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port != "" {
		host = host + ":" + port
	}
	return scheme + "://" + host
}

// accountPasswordLoopbackPeer reports whether the TCP peer is this host, the
// only case in which the node trusts forwarded headers.
func accountPasswordLoopbackPeer(request *http.Request) bool {
	split := netutil.SplitHostPort(request.RemoteAddr)
	host := split.Host
	if split.Error != nil {
		host = request.RemoteAddr
	}
	address := net.ParseIP(strings.TrimSpace(host))
	return address != nil && address.IsLoopback()
}

// accountPasswordRequestOrigin is the origin the request reached: https on
// TLS or when a loopback proxy forwards https, plus the Host header.
func accountPasswordRequestOrigin(request *http.Request) string {
	scheme := "http"
	if request.TLS != nil {
		scheme = "https"
	} else if accountPasswordLoopbackPeer(request) {
		forwarded := strings.ToLower(strings.TrimSpace(request.Header.Get("X-Forwarded-Proto")))
		first, _, _ := strings.Cut(forwarded, ",")
		first = strings.TrimSpace(first)
		if first == "https" || first == "http" {
			scheme = first
		}
	}
	return accountPasswordNormalizeOrigin(scheme + "://" + request.Host)
}

func accountPasswordBaseOrigin(configuration *settings.Config) string {
	parsed, err := url.Parse(strings.TrimSpace(configuration.BaseURL))
	if err != nil {
		return ""
	}
	return accountPasswordNormalizeOrigin(parsed.Scheme + "://" + parsed.Host)
}

// accountPasswordServesOrigin accepts the request's own origin and the
// configured base URL's origin.
func accountPasswordServesOrigin(configuration *settings.Config, request *http.Request, origin string) bool {
	if origin == "" {
		return false
	}
	if origin == accountPasswordRequestOrigin(request) {
		return true
	}
	base := accountPasswordBaseOrigin(configuration)
	return base != "" && origin == base
}
