package peers

import (
	"mesh/internal/signing"
	"mesh/internal/wire"
)

type Token struct {
	Node   string
	Secret string
}

type nodeTokenDecision struct {
	Status int32
	Error  string
	Node   string
}

var LanIdentityRequired = "LAN mesh requires signed peer identity"
var SignedIdentityRequired = "signed peer identity required"
var InvalidToken = "invalid node token"

func ParseToken(value string) Token {
	cut := wire.Cut(wire.TrimSpace(value), 58)
	if !cut.Found {
		return Token{}
	}
	node := wire.TrimSpace(cut.Before)
	secret := wire.TrimSpace(cut.After)
	if secret == "" || !wire.ValidUserID(node) {
		return Token{}
	}
	return Token{Node: node, Secret: secret}
}

func NodeTokenDecide(configured string, presented string, lanOnly bool) nodeTokenDecision {
	if lanOnly {
		return nodeTokenDecision{Status: 401, Error: "LAN mesh requires signed peer identity"}
	}
	expected := ParseToken(configured)
	if expected.Node == "" {
		return nodeTokenDecision{Status: 401, Error: "signed peer identity required"}
	}
	candidate := ParseToken(presented)
	if candidate.Node == "" || !signing.EqualText(expected.Node, candidate.Node) || !signing.EqualText(expected.Secret, candidate.Secret) {
		return nodeTokenDecision{Status: 401, Error: "invalid node token"}
	}
	return nodeTokenDecision{Node: candidate.Node}
}
