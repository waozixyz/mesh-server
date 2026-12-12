package main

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

func nodeTokenParseToken(value string) Token {
	cut := wireTextCut(wireTextTrimSpace(value), 58)
	if !cut.Found {
		return Token{}
	}
	node := wireTextTrimSpace(cut.Before)
	secret := wireTextTrimSpace(cut.After)
	if secret == "" || !identityValidUserID(node) {
		return Token{}
	}
	return Token{Node: node, Secret: secret}
}

func nodeTokenDecide(configured string, presented string, lan_only bool) nodeTokenDecision {
	if lan_only {
		return nodeTokenDecision{Status: 401, Error: "LAN mesh requires signed peer identity"}
	}
	expected := nodeTokenParseToken(configured)
	if expected.Node == "" {
		return nodeTokenDecision{Status: 401, Error: "signed peer identity required"}
	}
	candidate := nodeTokenParseToken(presented)
	if candidate.Node == "" || !constantTimeConstantTimeTextEqual(expected.Node, candidate.Node) || !constantTimeConstantTimeTextEqual(expected.Secret, candidate.Secret) {
		return nodeTokenDecision{Status: 401, Error: "invalid node token"}
	}
	return nodeTokenDecision{Node: candidate.Node}
}
