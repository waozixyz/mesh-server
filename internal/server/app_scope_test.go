package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"mesh/internal/catalog"
	"mesh/internal/protocol"
)

type ScopeRecorder = httptest.ResponseRecorder

type ScopeReader = strings.Reader

func appScopeTestReadRegistration(value string) catalog.AppDecodeResult {
	body := io.Reader(strings.NewReader(value))
	request := httptest.NewRequest("POST", "/api/v1/apps", body)
	recorder := http.ResponseWriter(httptest.NewRecorder())
	return appHTTPReadRegistration(recorder, request, 1048576)
}

func appScopeTestAppRegistrationOwnsItsDeclaredScopes(test *testing.T) {
	valid := "{\"app_id\":\"ukuvota\",\"display_name\":\"Ukuvota\",\"status\":\"active\",\"collections\":[{\"collection_prefix\":\"private.ukuvota.v1.records.*\",\"visibility\":\"private\"}],\"features\":[{\"id\":\"records.sync\",\"collections\":[\"private.ukuvota.v1.records.*\"]}]}"
	accepted := appScopeTestReadRegistration(valid)
	if accepted.Error != nil {
		arguments := [1]any{accepted.Error}
		test.Fatalf("own scope rejected: %v", arguments[:1:1]...)
	}
	foreign := "{\"app_id\":\"ukuvota\",\"display_name\":\"Ukuvota\",\"status\":\"active\",\"collections\":[{\"collection_prefix\":\"private.krait.v1.records.*\",\"visibility\":\"private\"}]}"
	foreignScope := appScopeTestReadRegistration(foreign)
	if foreignScope.Error == nil {
		test.Fatal("app registration accepted another app's scope")
	}
	mismatchedVisibility := "{\"app_id\":\"ukuvota\",\"display_name\":\"Ukuvota\",\"status\":\"active\",\"collections\":[{\"collection_prefix\":\"public.ukuvota.v1.records.*\",\"visibility\":\"private\"}]}"
	visibility := appScopeTestReadRegistration(mismatchedVisibility)
	if visibility.Error == nil {
		test.Fatal("app registration accepted a visibility mismatch")
	}
}

func TestAppRegistrationOwnsItsDeclaredScopes(t *testing.T) {
	appScopeTestAppRegistrationOwnsItsDeclaredScopes(t)
}

func appScopeTestAppFeatureReferencesDeclaredScope(test *testing.T) {
	var collections [1]protocol.AppCollection
	collections[0] = protocol.AppCollection{CollectionPrefix: "private.ukuvota.v1.records.*", Visibility: "private"}
	featureScopes := [1]string{"private.ukuvota.v1.archive.*"}
	features := [1]protocol.AppFeature{protocol.AppFeature{ID: "archive.sync", Collections: featureScopes[:1:1]}}
	var keys [1]catalog.AppKey
	var appKey catalog.AppKey
	appKey.KeyID = "main-key"
	appKey.Algorithm = "Ed25519"
	appKey.PublicKey = strings.Repeat("00", 32)
	keys[0] = appKey
	manifest := catalog.AppManifest{ManifestVersion: 1, AppID: "ukuvota", DisplayName: "Ukuvota", Status: "active", Collections: collections[:1:1], Features: features[:1:1], Keys: keys[:1:1]}
	if catalog.ManifestValidate(manifest, time.Now().Unix()) == "" {
		test.Fatal("manifest feature accepted an undeclared scope")
	}
}

func TestAppFeatureReferencesDeclaredScope(t *testing.T) {
	appScopeTestAppFeatureReferencesDeclaredScope(t)
}

func appScopeTestInbeReleasedAndCurrentScopesRemainValid(test *testing.T) {
	var scopes [5]protocol.AppCollection
	scopes[0] = protocol.AppCollection{CollectionPrefix: "inbe.habits", Visibility: "private"}
	scopes[1] = protocol.AppCollection{CollectionPrefix: "inbe.habit_days", Visibility: "private"}
	scopes[2] = protocol.AppCollection{CollectionPrefix: "inbe.sessions", Visibility: "private"}
	scopes[3] = protocol.AppCollection{CollectionPrefix: "private.inbe.v1.records.*", Visibility: "private"}
	scopes[4] = protocol.AppCollection{CollectionPrefix: "shared.inbe.v1.records.*", Visibility: "shared"}
	for _, value := range scopes[:5:5][:] {
		if !protocol.ScopeAppOwnsDeclaredScope("inbe", value) {
			arguments := [1]any{value}
			test.Fatalf("Inbe scope rejected: %#v", arguments[:1:1]...)
		}
	}
}

func TestInbeReleasedAndCurrentScopesRemainValid(t *testing.T) {
	appScopeTestInbeReleasedAndCurrentScopesRemainValid(t)
}

func appScopeTestSignedTransactionContextIsNotCallerDefined(test *testing.T) {
	tx := protocol.SignedTxEnvelope{ProtocolVersion: 6, SignatureContext: "attacker-context"}
	message := protocol.TransactionCanonicalMessage("mesh-tx-v1", tx)
	prefix := [2]string{"mesh-tx-v1", ""}
	if !strings.HasPrefix(message, strings.Join(prefix[:2:2], "\n")) || strings.Contains(message, "attacker-context") {
		arguments := [1]any{message}
		test.Fatalf("canonical transaction context was caller-controlled: %q", arguments[:1:1]...)
	}
}

func TestSignedTransactionContextIsNotCallerDefined(t *testing.T) {
	appScopeTestSignedTransactionContextIsNotCallerDefined(t)
}
