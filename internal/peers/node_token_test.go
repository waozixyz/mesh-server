package peers

import "testing"

type nodeTokenTestCase struct {
	Name       string
	Configured string
	Presented  string
	LanOnly    bool
	Status     int32
	Error      string
	Node       string
}

var NodeA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
var Bound = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa:secret"

func nodeTokenTestContractNodeTokenDecisions(test *testing.T) {
	var cases [8]nodeTokenTestCase
	cases[0] = nodeTokenTestCase{Name: "LAN only", Configured: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa:secret", Presented: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa:secret", LanOnly: true, Status: 401, Error: "LAN mesh requires signed peer identity"}
	cases[1] = nodeTokenTestCase{Name: "no token configured", Configured: "", Presented: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa:secret", Status: 401, Error: "signed peer identity required"}
	cases[2] = nodeTokenTestCase{Name: "bare token configured", Configured: "mesh-secret", Presented: "mesh-secret", Status: 401, Error: "signed peer identity required"}
	cases[3] = nodeTokenTestCase{Name: "configured node ID invalid", Configured: "not-a-node:secret", Presented: "not-a-node:secret", Status: 401, Error: "signed peer identity required"}
	cases[4] = nodeTokenTestCase{Name: "nothing presented", Configured: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa:secret", Presented: "", Status: 401, Error: "invalid node token"}
	cases[5] = nodeTokenTestCase{Name: "wrong secret", Configured: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa:secret", Presented: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa:other", Status: 401, Error: "invalid node token"}
	cases[6] = nodeTokenTestCase{Name: "other node", Configured: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa:secret", Presented: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb:secret", Status: 401, Error: "invalid node token"}
	cases[7] = nodeTokenTestCase{Name: "matching token", Configured: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa:secret", Presented: "  aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa : secret ", Node: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}
	for _, it := range cases {
		decision := NodeTokenDecide(it.Configured, it.Presented, it.LanOnly)
		if decision.Status != it.Status || decision.Error != it.Error || decision.Node != it.Node {
			arguments := [7]any{it.Name, decision.Status, decision.Error, decision.Node, it.Status, it.Error, it.Node}
			test.Fatalf("%s: got %d %q %q, want %d %q %q", arguments[:7:7]...)
		}
	}
}

func TestContractNodeTokenDecisions(t *testing.T) {
	nodeTokenTestContractNodeTokenDecisions(t)
}
