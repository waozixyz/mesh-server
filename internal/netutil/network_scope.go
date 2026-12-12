// Package netutil applies network scope rules to addresses, connections and HTTP
// clients.
package netutil

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"mesh/internal/wire"
	"mesh/native"
)

type NetworkScope struct {
	LANOnly  bool
	Networks []string
}

type NetworkMiddleware struct {
	Scope NetworkScope
	Next  http.Handler
}

type ScopedDialer struct {
	Scope NetworkScope
}

type NetworkParseResult struct {
	Ip      net.IP
	Network *net.IPNet
	Error   error
}

type ConnectionResult struct {
	Value net.Conn
	Error error
}

type AddressesResult struct {
	Value []net.IPAddr
	Error error
}

type InterfaceAddressesResult struct {
	Value []net.Addr
	Error error
}

type NetworkRedirect func(*http.Request, []*http.Request) error

func parseCIDRRaw(value string) NetworkParseResult {
	var result NetworkParseResult
	result.Ip, result.Network, result.Error = net.ParseCIDR(value)
	return result
}

func mask(network *net.IPNet) []byte {
	return network.Mask
}

func defaultResolver() *net.Resolver {
	return net.DefaultResolver
}

func interfaceAddresses() InterfaceAddressesResult {
	var result InterfaceAddressesResult
	result.Value, result.Error = net.InterfaceAddrs()
	return result
}

func lookup(resolver *net.Resolver, ctx context.Context, host string) AddressesResult {
	var result AddressesResult
	result.Value, result.Error = resolver.LookupIPAddr(ctx, host)
	return result
}

func dialRaw(dialer *net.Dialer, ctx context.Context, network string, address string) ConnectionResult {
	var result ConnectionResult
	result.Value, result.Error = dialer.DialContext(ctx, network, address)
	return result
}

func setTransport(client *http.Client, transport *http.Transport) {
	client.Transport = transport
}

func setRedirect(client *http.Client, callback NetworkRedirect) {
	client.CheckRedirect = callback
}

func lastResponse() error {
	return http.ErrUseLastResponse
}

func ParseCIDR(value string) NetworkParseResult {
	return parseCIDRRaw(value)
}

func Contains(network *net.IPNet, ip net.IP) bool {
	return network.Contains(ip)
}

func NetworkIP(network *net.IPNet) net.IP {
	return network.IP
}

func ParseNetworks(value string) []string {
	var result []string
	if value == "" {
		return result
	}
	result = strings.Split(value, ",")
	var index int64 = 0
	for index < int64(len(result)) {
		result[index] = wire.TrimSpace(result[index])
		index++
	}
	return result
}

func ValidNetworks(networks []string) bool {
	if len(networks) == 0 {
		return false
	}
	for _, value := range networks {
		if !privateRange(value) {
			return false
		}
	}
	return true
}

func privateRange(value string) bool {
	candidate := ParseCIDR(value)
	if candidate.Error != nil || candidate.Network == nil {
		return false
	}
	return networkAddressIsLocalRange([]byte(NetworkIP(candidate.Network)), mask(candidate.Network))
}

func Narrower(child *net.IPNet, parent *net.IPNet) bool {
	return networkAddressMaskContains(mask(parent), mask(child))
}

func allowsIP(scope NetworkScope, ip net.IP) bool {
	if !scope.LANOnly {
		return true
	}
	classification := AddressClass(networkAddressClassify([]byte(ip)))
	if classification == AddressClass(1) {
		return true
	}
	if classification == AddressClass(0) {
		return false
	}
	for _, value := range scope.Networks {
		parsed := ParseCIDR(value)
		if parsed.Error == nil && Contains(parsed.Network, ip) {
			return true
		}
	}
	return false
}

func AllowsAddress(scope NetworkScope, address string) bool {
	split := SplitHostPort(address)
	if split.Error != nil {
		return false
	}
	host := strings.Split(split.Host, "%")
	return allowsIP(scope, net.ParseIP(host[0]))
}

func Validate(scope NetworkScope, address string) error {
	if !scope.LANOnly {
		return nil
	}
	if !ValidNetworks(scope.Networks) || !AllowsAddress(scope, address) {
		return errors.New("LAN-only nodes require explicit private LAN networks and a local bind address")
	}
	local := interfaceAddresses()
	if local.Error != nil {
		return local.Error
	}
	for _, declared := range scope.Networks {
		child := ParseCIDR(declared)
		connected := false
		for _, iface := range local.Value {
			parent := ParseCIDR(iface.String())
			if parent.Error == nil && Contains(parent.Network, NetworkIP(child.Network)) && Narrower(child.Network, parent.Network) {
				connected = true
			}
		}
		if !connected {
			return errors.New("LAN network is not within a connected local subnet")
		}
	}
	return nil
}

func Wrap(scope NetworkScope, next http.Handler) http.Handler {
	if !scope.LANOnly {
		return next
	}
	value := new(NetworkMiddleware)
	value.Scope = scope
	value.Next = next
	return http.Handler(value)
}

func serveHTTP(middleware *NetworkMiddleware, writer http.ResponseWriter, request *http.Request) {
	if !AllowsAddress(middleware.Scope,
		request.RemoteAddr) {
		writer.WriteHeader(403)
		return
	}
	middleware.Next.ServeHTTP(writer, request)
}

func (middleware *NetworkMiddleware) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	serveHTTP(middleware, writer, request)
}

func noRedirect(request *http.Request, previous []*http.Request) error {
	return lastResponse()
}

func dialContext(scoped *ScopedDialer, ctx context.Context, network string, address string) ConnectionResult {
	var result ConnectionResult
	split := SplitHostPort(address)
	if split.Error != nil {
		return ConnectionResult{Error: split.Error}
	}
	resolved := lookup(defaultResolver(), ctx, split.Host)
	if resolved.Error != nil {
		return ConnectionResult{Error: resolved.Error}
	}
	for _, ip := range resolved.Value {
		if !allowsIP(scoped.Scope,
			ip.IP) {
			return ConnectionResult{Error: errors.New("peer is outside the node LAN")}
		}
	}
	if len(resolved.Value) == 0 {
		return ConnectionResult{Error: errors.New("peer has no LAN address")}
	}
	dialer := new(net.Dialer)
	for _, ip := range resolved.Value {
		result = dialRaw(dialer, ctx, network, net.JoinHostPort(ip.String(), split.Port))
		if result.Error == nil {
			return result
		}
	}
	return result
}

func (scoped *ScopedDialer) DialContext(ctx context.Context, network string, address string) (net.Conn, error) {
	result := dialContext(scoped, ctx, network, address)
	return result.Value, result.Error
}

func Client(scope NetworkScope, timeout time.Duration) *http.Client {
	client := HTTPNewClient(timeout)
	if scope.LANOnly {
		transport := new(http.Transport)
		dialer := new(ScopedDialer)
		dialer.Scope = scope
		native.InstallDial(transport, native.ContextDialer(dialer))
		setTransport(client, transport)
		setRedirect(client, noRedirect)
	}
	return client
}
