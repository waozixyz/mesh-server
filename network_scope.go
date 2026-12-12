package main

import (
	"mesh/native"
	"net"
	"net/http"
	"strings"
)

type NetworkScope struct {
	LANOnly  bool
	Networks []string
}

type NetworkHandler = http.Handler

type NetworkMiddleware struct {
	Scope NetworkScope
	Next  NetworkHandler
}

type ScopedDialer struct {
	Scope NetworkScope
}

type IPNetwork = net.IPNet

type NetConn = net.Conn

type SocketDialer = net.Dialer

type HTTPTransport = http.Transport

type IPAddress = net.IPAddr

type DNSResolver = net.Resolver

type InterfaceAddress = net.Addr

type NetworkParseResult struct {
	Ip      IP
	Network *IPNetwork
	Error   Error
}

type ConnectionResult struct {
	Value NetConn
	Error Error
}

type AddressesResult struct {
	Value []IPAddress
	Error Error
}

type InterfaceAddressesResult struct {
	Value []InterfaceAddress
	Error Error
}

type TransportDialer = native.ContextDialer

type NetworkRedirect func(*Request, []*Request) Error

func networkScopeParseCIDRRaw(Value string) NetworkParseResult {
	var result NetworkParseResult
	result.Ip, result.Network, result.Error = net.ParseCIDR(Value)
	return result
}

func networkScopeMask(Network *IPNetwork) []byte {
	return Network.Mask
}

func networkScopeNetworkIPRaw(Network *IPNetwork) IP {
	return Network.IP
}

func networkScopeDefaultResolver() *DNSResolver {
	return net.DefaultResolver
}

func networkScopeInterfaceAddresses() InterfaceAddressesResult {
	var result InterfaceAddressesResult
	result.Value, result.Error = net.InterfaceAddrs()
	return result
}

func networkScopeLookup(Resolver *DNSResolver, Context Context, Host string) AddressesResult {
	var result AddressesResult
	result.Value, result.Error = Resolver.LookupIPAddr(Context, Host)
	return result
}

func networkScopeAddressIP(Address IPAddress) IP {
	return Address.IP
}

func networkScopeDialRaw(Dialer *SocketDialer, Context Context, Network string, Address string) ConnectionResult {
	var result ConnectionResult
	result.Value, result.Error = Dialer.DialContext(Context, Network, Address)
	return result
}

func networkScopeSetTransport(Client *Client, Transport *HTTPTransport) {
	Client.Transport = Transport
}

func networkScopeSetRedirect(Client *Client, Callback NetworkRedirect) {
	Client.CheckRedirect = Callback
}

func networkScopeLastResponse() Error {
	return http.ErrUseLastResponse
}

func networkScopeParseCIDR(value string) NetworkParseResult {
	return networkScopeParseCIDRRaw(value)
}

func networkScopeContains(network *IPNetwork, ip IP) bool {
	return network.Contains(ip)
}

func networkScopeNetworkIP(network *IPNetwork) IP {
	return networkScopeNetworkIPRaw(network)
}

func networkScopeParseNetworks(value string) []string {
	var result []string
	if value == "" {
		return result
	}
	result = strings.Split(value, ",")
	var index int64 = 0
	for index < int64(len(result)) {
		result[index] = wireTextTrimSpace(result[index])
		index++
	}
	return result
}

func networkScopeValidNetworks(networks []string) bool {
	if len(networks) == 0 {
		return false
	}
	for _, value := range networks {
		if !networkScopePrivateRange(value) {
			return false
		}
	}
	return true
}

func networkScopePrivateRange(value string) bool {
	candidate := networkScopeParseCIDR(value)
	if candidate.Error != nil || candidate.Network == nil {
		return false
	}
	return networkAddressIsLocalRange([]byte(networkScopeNetworkIP(candidate.Network)), networkScopeMask(candidate.Network))
}

func networkScopeNarrower(child *IPNetwork, parent *IPNetwork) bool {
	return networkAddressMaskContains(networkScopeMask(parent), networkScopeMask(child))
}

func networkScopeAllowsIP(scope NetworkScope, ip IP) bool {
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
		parsed := networkScopeParseCIDR(value)
		if parsed.Error == nil && networkScopeContains(parsed.Network, ip) {
			return true
		}
	}
	return false
}

func networkScopeAllowsAddress(scope NetworkScope, address string) bool {
	split := netSplitHostPort(address)
	if split.Error != nil {
		return false
	}
	host := strings.Split(split.Host, "%")
	return networkScopeAllowsIP(scope, netParseIP(host[0]))
}

func networkScopeValidate(scope NetworkScope, address string) Error {
	if !scope.LANOnly {
		return nil
	}
	if !networkScopeValidNetworks(scope.Networks) || !networkScopeAllowsAddress(scope, address) {
		return errorsNew("LAN-only nodes require explicit private LAN networks and a local bind address")
	}
	local := networkScopeInterfaceAddresses()
	if local.Error != nil {
		return local.Error
	}
	for _, declared := range scope.Networks {
		child := networkScopeParseCIDR(declared)
		connected := false
		for _, iface := range local.Value {
			parent := networkScopeParseCIDR(iface.String())
			if parent.Error == nil && networkScopeContains(parent.Network, networkScopeNetworkIP(child.Network)) && networkScopeNarrower(child.Network, parent.Network) {
				connected = true
			}
		}
		if !connected {
			return errorsNew("LAN network is not within a connected local subnet")
		}
	}
	return nil
}

func networkScopeWrap(scope NetworkScope, next NetworkHandler) NetworkHandler {
	if !scope.LANOnly {
		return next
	}
	value := new(NetworkMiddleware)
	value.Scope = scope
	value.Next = next
	return NetworkHandler(value)
}

func networkScopeServeHTTP(middleware *NetworkMiddleware, writer ResponseWriter, request *Request) {
	if !networkScopeAllowsAddress(middleware.Scope,
		httpRemoteAddress(request)) {
		httpWriteHeader(writer, 403)
		return
	}
	middleware.Next.ServeHTTP(writer, request)
}

func (receiver *NetworkMiddleware) ServeHTTP(argument1 ResponseWriter, argument2 *Request) {
	networkScopeServeHTTP(receiver, argument1, argument2)
}

func networkScopeNoRedirect(request *Request, previous []*Request) Error {
	return networkScopeLastResponse()
}

func networkScopeDialContext(scoped *ScopedDialer, context Context, network string, address string) ConnectionResult {
	var result ConnectionResult
	split := netSplitHostPort(address)
	if split.Error != nil {
		return ConnectionResult{Error: split.Error}
	}
	resolved := networkScopeLookup(networkScopeDefaultResolver(), context, split.Host)
	if resolved.Error != nil {
		return ConnectionResult{Error: resolved.Error}
	}
	for _, ip := range resolved.Value {
		if !networkScopeAllowsIP(scoped.Scope,
			networkScopeAddressIP(ip)) {
			var value_3 ConnectionResult
			value_3.Error = errorsNew("peer is outside the node LAN")
			return value_3
		}
	}
	if len(resolved.Value) == 0 {
		var value_5 ConnectionResult
		value_5.Error = errorsNew("peer has no LAN address")
		return value_5
	}
	dialer := new(SocketDialer)
	for _, ip := range resolved.Value {
		result = networkScopeDialRaw(dialer, context, network, net.JoinHostPort(ip.String(), split.Port))
		if result.Error == nil {
			return result
		}
	}
	return result
}

func (receiver *ScopedDialer) DialContext(argument1 Context, argument2 string, argument3 string) (NetConn, Error) {
	result := networkScopeDialContext(receiver, argument1, argument2, argument3)
	return result.Value, result.Error
}

func networkScopeClient(scope NetworkScope, timeout Duration) *Client {
	client := httpNewClient(timeout)
	if scope.LANOnly {
		transport := new(HTTPTransport)
		dialer := new(ScopedDialer)
		dialer.Scope = scope
		native.InstallDial(transport, TransportDialer(dialer))
		networkScopeSetTransport(client, transport)
		networkScopeSetRedirect(client, networkScopeNoRedirect)
	}
	return client
}
