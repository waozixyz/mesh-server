package server

import (
	"context"
	"log/slog"
	"net"
	"strconv"
	"strings"

	"github.com/grandcat/zeroconf"

	"mesh/internal/netutil"
	"mesh/internal/settings"
)

type RegistrationResult struct {
	Value *zeroconf.Server
	Error error
}

type PortResult struct {
	Value int
	Error error
}

type RegisterService func(string, string, string, int, []string, []net.Interface) RegistrationResult

type ShutdownService func(*zeroconf.Server)

func discoveryAtoi(value string) PortResult {
	var result PortResult
	result.Value, result.Error = strconv.Atoi(value)
	return result
}

func discoveryRegisterRaw(instance string, service string, domain string, port int, text []string, interfaces []net.Interface) RegistrationResult {
	var result RegistrationResult
	result.Value, result.Error = zeroconf.Register(instance, service, domain, port, text, interfaces)
	return result
}

var ServiceName = "_daochi._tcp"
var Domain = "local."

func discoveryRegister(instance string, service string, domain string, port int, text []string, interfaces []net.Interface) RegistrationResult {
	return discoveryRegisterRaw(instance, service, domain, int(port), text, interfaces)
}

func discoveryShutdown(service *zeroconf.Server) {
	service.Shutdown()
}

func discoveryRun(configuration *settings.Config, identity *NodeIdentity, value context.Context, register RegisterService, shutdown ShutdownService) {
	if !configuration.LANDiscovery {
		return
	}
	port := discoveryListenerPort(configuration.Addr)
	if port.Error != nil {
		slog.Warn("LAN discovery disabled", "error", port.Error)
		return
	}
	var interfaces []net.Interface
	registered := register(discoveryInstanceName(configuration.NodeDisplayName, identity.ID), "_daochi._tcp", "local.", port.Value, discoveryText(identity.ID), interfaces)
	if registered.Error != nil {
		slog.Warn("LAN discovery unavailable", "error", registered.Error)
		return
	}
	slog.Info("advertising Mesh node on LAN", "node_id", identity.ID, "port", int(port.Value))
	defer shutdown(registered.Value)
	<-value.Done()
}

func discoveryListenerPort(address string) PortResult {
	split := netutil.SplitHostPort(address)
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
