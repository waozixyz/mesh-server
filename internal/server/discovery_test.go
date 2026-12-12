package server

import (
	"fmt"
	"reflect"
	"testing"
)

func discoveryTestLANDiscoveryMetadataContainsIdentityButNoTrustSecret(test *testing.T) {
	nodeID := "0123456789abcdef"
	name := discoveryInstanceName("Home", nodeID)
	if name != "Home 0123456789ab" {
		arguments := [1]any{name}
		test.Fatalf("instance name = %q", arguments[:1:1]...)
	}
	var want [4]string
	want[0] = fmt.Sprintf("id=%s", nodeID)
	want[1] = "protocol=6"
	want[2] = "trust=pairing-required"
	want[3] = "path=/api/v1/node"
	got := discoveryText(nodeID)
	if !reflect.DeepEqual(got, want[:4:4]) {
		arguments := [2]any{got, want[:4:4]}
		test.Fatalf("discovery text = %#v, want %#v", arguments[:2:2]...)
	}
}

func TestLANDiscoveryMetadataContainsIdentityButNoTrustSecret(t *testing.T) {
	discoveryTestLANDiscoveryMetadataContainsIdentityButNoTrustSecret(t)
}

func discoveryTestListenerPort(test *testing.T) {
	parsed := discoveryListenerPort("0.0.0.0:8080")
	if parsed.Error != nil {
		arguments := [1]any{parsed.Error}
		test.Fatalf("%v", arguments[:1:1]...)
	}
	if parsed.Value != 8080 {
		arguments := [1]any{parsed.Value}
		test.Fatalf("port = %d, want 8080", arguments[:1:1]...)
	}
}

func TestListenerPort(t *testing.T) {
	discoveryTestListenerPort(t)
}
