package main

import (
	"fmt"
	"reflect"
	"testing"
)

func discoveryTestLANDiscoveryMetadataContainsIdentityButNoTrustSecret(test *Test) {
	nodeID := "0123456789abcdef"
	name := discoveryInstanceName("Home", nodeID)
	if name != "Home 0123456789ab" {
		arguments := [1]any{name}
		testingTestFatalf(test, "instance name = %q", arguments[:1:1])
	}
	var value_1 [4]string
	value_1[0] = fmt.Sprintf("id=%s", nodeID)
	value_1[1] = "protocol=6"
	value_1[2] = "trust=pairing-required"
	value_1[3] = "path=/api/v1/node"
	want := value_1
	got := discoveryText(nodeID)
	if !reflect.DeepEqual(got, want[:4:4]) {
		arguments := [2]any{got, want[:4:4]}
		testingTestFatalf(test, "discovery text = %#v, want %#v", arguments[:2:2])
	}
}

func TestLANDiscoveryMetadataContainsIdentityButNoTrustSecret(export_arg_0 *testing.T) {
	discoveryTestLANDiscoveryMetadataContainsIdentityButNoTrustSecret(export_arg_0)
}

func discoveryTestListenerPort(test *Test) {
	parsed := discoveryListenerPort("0.0.0.0:8080")
	if parsed.Error != nil {
		arguments := [1]any{parsed.Error}
		testingTestFatalf(test, "%v", arguments[:1:1])
	}
	if parsed.Value != 8080 {
		arguments := [1]any{parsed.Value}
		testingTestFatalf(test, "port = %d, want 8080", arguments[:1:1])
	}
}

func TestListenerPort(export_arg_0 *testing.T) {
	discoveryTestListenerPort(export_arg_0)
}
