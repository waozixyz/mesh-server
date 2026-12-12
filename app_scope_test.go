package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

type ScopeRecorder = httptest.ResponseRecorder

type ScopeReader = strings.Reader

func appScopeTestReadRegistration(value string) AppDecodeResult {
	body := Reader(strings.NewReader(value))
	request := httptest.NewRequest("POST", "/api/v1/apps", body)
	recorder := ResponseWriter(httptest.NewRecorder())
	return appHttpReadRegistration(recorder, request, 1048576)
}

func appScopeTestAppRegistrationOwnsItsDeclaredScopes(test *Test) {
	valid := "{\"app_id\":\"ukuvota\",\"display_name\":\"Ukuvota\",\"status\":\"active\",\"collections\":[{\"collection_prefix\":\"private.ukuvota.v1.records.*\",\"visibility\":\"private\"}],\"features\":[{\"id\":\"records.sync\",\"collections\":[\"private.ukuvota.v1.records.*\"]}]}"
	accepted := appScopeTestReadRegistration(valid)
	if accepted.Error != nil {
		arguments := [1]any{accepted.Error}
		testingTestFatalf(test, "own scope rejected: %v", arguments[:1:1])
	}
	foreign := "{\"app_id\":\"ukuvota\",\"display_name\":\"Ukuvota\",\"status\":\"active\",\"collections\":[{\"collection_prefix\":\"private.krait.v1.records.*\",\"visibility\":\"private\"}]}"
	foreignScope := appScopeTestReadRegistration(foreign)
	if foreignScope.Error == nil {
		testingTestFatal(test, "app registration accepted another app's scope")
	}
	mismatchedVisibility := "{\"app_id\":\"ukuvota\",\"display_name\":\"Ukuvota\",\"status\":\"active\",\"collections\":[{\"collection_prefix\":\"public.ukuvota.v1.records.*\",\"visibility\":\"private\"}]}"
	visibility := appScopeTestReadRegistration(mismatchedVisibility)
	if visibility.Error == nil {
		testingTestFatal(test, "app registration accepted a visibility mismatch")
	}
}

func TestAppRegistrationOwnsItsDeclaredScopes(export_arg_0 *testing.T) {
	appScopeTestAppRegistrationOwnsItsDeclaredScopes(export_arg_0)
}

func appScopeTestAppFeatureReferencesDeclaredScope(test *Test) {
	var value_0 [1]AppCollection
	value_0[0] = AppCollection{CollectionPrefix: "private.ukuvota.v1.records.*", Visibility: "private"}
	collections := value_0
	featureScopes := [1]string{"private.ukuvota.v1.archive.*"}
	features := [1]AppFeature{AppFeature{ID: "archive.sync", Collections: featureScopes[:1:1]}}
	var value_4 [1]AppKey
	var value_5 AppKey
	value_5.KeyID = "main-key"
	value_5.Algorithm = "Ed25519"
	value_5.PublicKey = strings.Repeat("00", 32)
	value_4[0] = value_5
	keys := value_4
	manifest := AppManifest{ManifestVersion: 1, AppID: "ukuvota", DisplayName: "Ukuvota", Status: "active", Collections: collections[:1:1], Features: features[:1:1], Keys: keys[:1:1]}
	if manifestValidate(manifest, timeUnix(timeNow())) == "" {
		testingTestFatal(test, "manifest feature accepted an undeclared scope")
	}
}

func TestAppFeatureReferencesDeclaredScope(export_arg_0 *testing.T) {
	appScopeTestAppFeatureReferencesDeclaredScope(export_arg_0)
}

func appScopeTestInbeReleasedAndCurrentScopesRemainValid(test *Test) {
	var value_0 [5]AppCollection
	value_0[0] = AppCollection{CollectionPrefix: "inbe.habits", Visibility: "private"}
	value_0[1] = AppCollection{CollectionPrefix: "inbe.habit_days", Visibility: "private"}
	value_0[2] = AppCollection{CollectionPrefix: "inbe.sessions", Visibility: "private"}
	value_0[3] = AppCollection{CollectionPrefix: "private.inbe.v1.records.*", Visibility: "private"}
	value_0[4] = AppCollection{CollectionPrefix: "shared.inbe.v1.records.*", Visibility: "shared"}
	scopes := value_0
	{
		value_3 := scopes[:5:5][:]
		loop_view_1 := value_3[:len(value_3):len(value_3)]
		loop_count_1 := int64(len(loop_view_1))
		var loop_cursor_1 int64 = 0
		for loop_cursor_1 < loop_count_1 {
			loop_index_1 := loop_cursor_1
			value := loop_view_1[loop_index_1]
			if !scopeAppOwnsDeclaredScope("inbe", value) {
				arguments := [1]any{value}
				testingTestFatalf(test, "Inbe scope rejected: %#v", arguments[:1:1])
			}
			loop_cursor_1++
		}
	}
}

func TestInbeReleasedAndCurrentScopesRemainValid(export_arg_0 *testing.T) {
	appScopeTestInbeReleasedAndCurrentScopesRemainValid(export_arg_0)
}

func appScopeTestSignedTransactionContextIsNotCallerDefined(test *Test) {
	tx := SignedTxEnvelope{ProtocolVersion: 6, SignatureContext: "attacker-context"}
	message := transactionCanonicalMessage("mesh-tx-v1", tx)
	prefix := [2]string{"mesh-tx-v1", ""}
	if !strings.HasPrefix(message, strings.Join(prefix[:2:2], "\n")) || strings.Contains(message, "attacker-context") {
		arguments := [1]any{message}
		testingTestFatalf(test, "canonical transaction context was caller-controlled: %q", arguments[:1:1])
	}
}

func TestSignedTransactionContextIsNotCallerDefined(export_arg_0 *testing.T) {
	appScopeTestSignedTransactionContextIsNotCallerDefined(export_arg_0)
}
