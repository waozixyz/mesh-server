package server

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"net/http"
	"time"

	"mesh/internal/authn"
	"mesh/internal/protocol"
	"mesh/internal/settings"
	"mesh/internal/signing"
	"mesh/internal/wire"
)

type IssuerResult struct {
	Value ed25519.PrivateKey
	Error error
}

type TokenAuthorizationResult struct {
	Value          protocol.SignedTxEnvelope
	Signed         bool
	Authentication authn.AuthenticationResult
}

func tokenPolicyIssuerStatus(configuration settings.Config) string {
	if len(configuration.WaoziIssuerPrivateKey) == 64 {
		return "ok"
	}
	if len(configuration.WaoziIssuerPublicKey) == 32 {
		return "read_only"
	}
	return "disabled"
}

func tokenPolicyIssuer(configuration settings.Config, unavailable error) IssuerResult {
	var result IssuerResult
	if len(configuration.WaoziIssuerPrivateKey) != 64 {
		result.Error = unavailable
		return result
	}
	result.Value = configuration.WaoziIssuerPrivateKey
	return result
}

func tokenPolicyHasMoneroProduct(products map[string]protocol.TokenProduct) bool {
	keys := make([]string, 0, len(products))
	for key := range products {
		keys = append(keys, key)
	}
	for _, key := range keys {
		product := products[key]
		if product.TokenUnits > 0 && product.MoneroAtomicAmount > 0 {
			return true
		}
	}
	return false
}

func tokenPolicyShortHash(value string) string {
	hash := signing.SHA256Hex([]byte(value))
	return hash[0:16]
}

func tokenPolicyAuthorize(database *sql.DB, ctx context.Context, request *http.Request, body []byte, accountID string, appID string, assetID string, permission string, verify authn.VerifySignature, replayError error) TokenAuthorizationResult {
	var result TokenAuthorizationResult
	hasSignature := wire.TrimSpace(wire.HeaderValue(request.Header, "X-Mesh-Tx")) != ""
	if hasSignature {
		header := signedTxReadHeader(request)
		result.Authentication = header.Authentication
		if result.Authentication.Error != nil || result.Authentication.Status != 0 {
			return result
		}
		result.Authentication = signedTxVerifyRequest(database, ctx, request, body, header.Value, accountID, appID, verify, replayError, permission != "spend")
		if result.Authentication.Error != nil || result.Authentication.Status != 0 {
			return result
		}
		result.Value = header.Value
	}
	result.Signed = hasSignature
	if !protocol.ScopeValidTokenPolicyPermission(permission) {
		result.Authentication = authn.AuthenticationFailure(400, "invalid token permission")
		return result
	}
	policyExists := appStoreHasPolicy(database, ctx, appID)
	if policyExists.Error != nil {
		result.Authentication = authn.AuthenticationNativeFailure(policyExists.Error)
		return result
	}
	if !policyExists.Value {
		return result
	}
	permissionResult := appStorePermission(database, ctx, appID, assetID, permission)
	if permissionResult.Error != nil {
		result.Authentication = authn.AuthenticationNativeFailure(permissionResult.Error)
		return result
	}
	if !permissionResult.Found {
		result.Authentication = authn.AuthenticationFailure(403, "app token permission denied")
		return result
	}
	if !hasSignature && (permissionResult.Value.LegacyUnsignedUntil == 0 || time.Now().Unix() > permissionResult.Value.LegacyUnsignedUntil) {
		result.Authentication = authn.AuthenticationFailure(401, "signed transaction required")
	}
	return result
}
