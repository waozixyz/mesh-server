package main

import (
	"log/slog"
	"net"
	"strconv"
	"strings"

	"github.com/grandcat/zeroconf"
)

type Advertiser = zeroconf.Server

type Interface = net.Interface

type RegistrationResult struct {
	Value *Advertiser
	Error Error
}

type PortResult struct {
	Value int
	Error Error
}

type RegisterService func(string, string, string, int, []string, []Interface) RegistrationResult

type ShutdownService func(*Advertiser)

func discoveryAtoi(Value string) PortResult {
	var result PortResult
	result.Value, result.Error = strconv.Atoi(Value)
	return result
}

func discoveryRegisterRaw(Instance string, Service string, Domain string, Port int, Text []string, Interfaces []Interface) RegistrationResult {
	var result RegistrationResult
	result.Value, result.Error = zeroconf.Register(Instance, Service, Domain, Port, Text, Interfaces)
	return result
}

func discoveryShutdownAtReturn(Callback ShutdownService, Service *Advertiser) {
	Callback(Service)
}

var ServiceName = "_daochi._tcp"
var Domain = "local."

func discoveryRegister(instance string, service string, domain string, port int, text []string, interfaces []Interface) RegistrationResult {
	return discoveryRegisterRaw(instance, service, domain, int(port), text, interfaces)
}

func discoveryShutdown(service *Advertiser) {
	service.Shutdown()
}

func discoveryRun(configuration *Config, identity *NodeIdentity, value Context, register RegisterService, shutdown ShutdownService) {
	if !configuration.LANDiscovery {
		return
	}
	port := discoveryListenerPort(configuration.Addr)
	if port.Error != nil {
		slog.Warn("LAN discovery disabled", "error", port.Error)
		return
	}
	var interfaces []Interface
	registered := register(discoveryInstanceName(configuration.NodeDisplayName, identity.ID), "_daochi._tcp", "local.", port.Value, discoveryText(identity.ID), interfaces)
	if registered.Error != nil {
		slog.Warn("LAN discovery unavailable", "error", registered.Error)
		return
	}
	slog.Info("advertising Mesh node on LAN", "node_id", identity.ID, "port", int(port.Value))
	defer discoveryShutdownAtReturn(shutdown, registered.Value)
	var cases [1]ReflectSelectCase
	cases[0] = selectReceive(contextDone(value))
	selectSelect(cases[:1:1])
}

func discoveryListenerPort(address string) PortResult {
	split := netSplitHostPort(address)
	if split.Error != nil {
		var result PortResult
		result.Error = split.Error
		return result
	}
	return discoveryAtoi(split.Port)
}

func discoveryInstanceName(displayName string, nodeID string) string {
	name := strings.TrimSpace(displayName)
	if name == "" {
		name = "Mesh Node"
	}
	if len(nodeID) > 12 {
		nodeID = nodeID[:12]
	}
	parts := []string{name, " ", nodeID}
	return strings.Join(parts, "")
}

func discoveryText(nodeID string) []string {
	value := make([]string, 4)
	parts := []string{"id=", nodeID}
	value[0] = strings.Join(parts, "")
	value[1] = "protocol=6"
	value[2] = "trust=pairing-required"
	value[3] = "path=/api/v1/node"
	return value
}
