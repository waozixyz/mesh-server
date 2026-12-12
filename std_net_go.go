package main

import "net"

type IP = net.IP

type HostPort struct {
	Host  string
	Port  string
	Error Error
}

func netSplitRaw(Address string) HostPort {
	var result HostPort
	result.Host, result.Port, result.Error = net.SplitHostPort(Address)
	return result
}

func netSplitHostPort(address string) HostPort {
	return netSplitRaw(address)
}

func netParseIP(address string) IP {
	return net.ParseIP(address)
}

func netValidIP(value IP) bool {
	return len(value) != 0
}

func netFormatIP(value IP) string {
	return value.String()
}

func netIsLoopback(value IP) bool {
	return value.IsLoopback()
}
