package netutil

import "net"

type HostPort struct {
	Host  string
	Port  string
	Error error
}

func SplitHostPort(address string) HostPort {
	var result HostPort
	result.Host, result.Port, result.Error = net.SplitHostPort(address)
	return result
}

func ValidIP(value net.IP) bool {
	return len(value) != 0
}
