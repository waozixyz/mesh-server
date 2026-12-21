package server

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"mesh/internal/catalog"
	"mesh/internal/protocol"
)

// This fixture was extracted from the original Go declarations before their
// port. It protects exported field names, Go storage types, order and tags.
func TestContractProtocolRecordsKeepReleasedLayout(t *testing.T) {
	data, err := os.ReadFile("../../testdata/protocol_records.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Records map[string][]struct {
			Name string
			Type string
			Tag  string
		}
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	records := []any{
		AccountExportResponse{},
		SyncDiagnosticReport{},
		SyncRequest{},
		SyncChanges{},
		SyncResponse{},
		CleanData{},
		SyncLog{},
		SyncOp{},
		SocialSnapshot{},
		EncryptedPayload{},
		protocol.SignedAppGrantRequest{},
		catalog.AppRegistryResponse{},
		catalog.AppRegistration{},
		catalog.SignedAppRegistrationRequest{},
		catalog.AppManifest{},
		catalog.TokenPolicy{},
		catalog.AppKey{},
		protocol.AliasRequest{},
		protocol.AliasResponse{},
		protocol.AppCollection{},
		protocol.AppFeature{},
		protocol.AppGrant{},
		protocol.AppGrantRequest{},
		protocol.AppGrantsResponse{},
		protocol.AppRecordsResponse{},
		protocol.AppStorageUsage{},
		protocol.ChallengeResponse{},
		protocol.CleanHabitDay{},
		protocol.CollectionStorageUsage{},
		protocol.DeleteRequest{},
		protocol.DeleteWithKeyRequest{},
		protocol.EncryptedRecord{},
		protocol.Friend{},
		protocol.FriendRequest{},
		protocol.FriendRequestActionRequest{},
		protocol.FriendRequestCreateRequest{},
		protocol.FriendRequestResponse{},
		protocol.FriendRequestsResponse{},
		protocol.FriendStatRow{},
		protocol.FriendStatsResponse{},
		protocol.FriendsResponse{},
		protocol.GooglePurchaseVerifyRequest{},
		protocol.Habit{},
		protocol.HabitDay{},
		protocol.LegacyProtocol{},
		protocol.LoginRequest{},
		protocol.LoginResponse{},
		protocol.MeditationLog{},
		protocol.MoneroAccountAddress{},
		protocol.MoneroAddressResponse{},
		protocol.MoneroDeposit{},
		protocol.MoneroDepositsResponse{},
		protocol.MoneroInvoiceRequest{},
		protocol.MoneroInvoiceResponse{},
		protocol.MoneroRate{},
		protocol.NodePeer{},
		protocol.NodeStorageUsage{},
		protocol.NodeSyncPolicy{},
		protocol.NodeUsage{},
		protocol.ProfileIconRequest{},
		protocol.ProfileIconResponse{},
		protocol.ProfileMetric{},
		protocol.ProfileStatsRequest{},
		protocol.ProfileStatsResponse{},
		protocol.Session{},
		protocol.SessionRound{},
		protocol.StorageBucketUsage{},
		protocol.SyncAuditEntry{},
		protocol.SyncDiagnostics{},
		protocol.SyncResult{},
		protocol.TokenAsset{},
		protocol.TokenAssetsResponse{},
		protocol.TokenBalanceResponse{},
		protocol.TokenCheckpoint{},
		protocol.TokenIssuerResponse{},
		protocol.TokenLedgerResponse{},
		protocol.TokenProduct{},
		protocol.TokenProductsResponse{},
		protocol.TokenPurchaseResponse{},
		protocol.TokenReceipt{},
		protocol.TokenSpendRequest{},
		protocol.TokenSpendResponse{},
	}
	if len(records) != len(fixture.Records) {
		t.Fatal("record inventory differs from original layout fixture")
	}
	// The fixture predates the package split and stores local Go types without qualifiers.
	localNames := strings.NewReplacer("server.", "", "protocol.", "", "catalog.", "")
	for _, record := range records {
		typ := reflect.TypeOf(record)
		t.Run(typ.Name(), func(t *testing.T) {
			fields, found := fixture.Records[typ.Name()]
			extensions := map[string]map[string]string{
				"AppManifest":          {"ManifestSequence": "int64", "LANOnly": "bool", "LANNetworks": "[]string", "RegistrationNodeID": "string"},
				"DeleteRequest":        {"TotpCode": "string", "RecoveryCode": "string", "TwoFactorCode": "string"},
				"DeleteWithKeyRequest": {"TotpCode": "string", "RecoveryCode": "string", "TwoFactorCode": "string"},
				"MoneroDeposit":        {"UsdCents": "int64", "UsdUpdatedAt": "int64", "UsdSources": "string"},
				"NodeSyncPolicy":       {"Accounts": "[]string"},
				"SyncResponse":         {"AccountStorage": "*server.AccountStorage", "PackageSequence": "int64"},
				"EncryptedRecord":      {"PackedNonce": "string", "PackedCiphertext": "string", "FreeBytes": "int64"},
				"FriendStatRow":        {"GameIcon": "int"},
				"LoginRequest":         {"Restore": "bool", "PasswordGrant": "string", "TotpCode": "string", "RecoveryCode": "string", "TwoFactorCode": "string"},
				"LoginResponse":        {"HeldUntil": "int64"},
				"TokenBalanceResponse": {"SharedBalance": "int64", "ScopedBalance": "int64", "SpendableBalance": "int64"},
			}
			expectedExtensions := extensions[typ.Name()]
			if !found || typ.NumField() != len(fields)+len(expectedExtensions) {
				t.Fatal("record field inventory changed")
			}
			original := make([]reflect.StructField, 0, len(fields))
			for index := 0; index < typ.NumField(); index++ {
				field := typ.Field(index)
				if storageType, added := expectedExtensions[field.Name]; added {
					if field.Type.String() != storageType || !strings.Contains(field.Tag.Get("json"), ",omitempty") {
						t.Fatalf("optional protocol extension changed: %+v", field)
					}
					continue
				}
				original = append(original, field)
			}
			if len(original) != len(fields) {
				t.Fatal("released fields were removed")
			}
			for index, expected := range fields {
				field := original[index]
				actualType := localNames.Replace(field.Type.String())
				typeMatches := actualType == expected.Type
				if expected.Type == "json.RawMessage" {
					// With jsonv2, reflection prints the alias target jsontext.Value.
					typeMatches = field.Type == reflect.TypeFor[json.RawMessage]()
				}
				if field.Name != expected.Name || !typeMatches || string(field.Tag) != expected.Tag {
					t.Fatalf("field %d = %s %s %q; want %s %s %q", index,
						field.Name, actualType, field.Tag, expected.Name, expected.Type, expected.Tag)
				}
				actualJSON, err := json.Marshal(record)
				if err != nil {
					t.Fatal(err)
				}
				releasedJSON, err := json.Marshal(reflect.New(reflect.StructOf(original)).Elem().Interface())
				if err != nil || string(actualJSON) != string(releasedJSON) {
					t.Fatal("optional fields changed the released zero-value wire format")
				}
			}
		})
	}
}
