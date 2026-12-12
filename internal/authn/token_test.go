package authn

import (
	"strconv"
	"strings"
	"testing"

	tokenOracle "mesh/testdata/token_oracle"
)

func tokenTestReleasedVerifyRaw(secret []byte, value string, now int64) AuthTokenResult {
	var result AuthTokenResult
	result.Value, result.Error = tokenOracle.Verify(secret, value, now)
	return result
}

func tokenTestPayload(user string, expiry int64) string {
	var fields [4]string
	fields[0] = "v1"
	fields[1] = user
	fields[2] = strconv.FormatInt(int64(expiry), 10)
	fields[3] = ""
	return strings.Join(fields[:4:4], "\n")
}

func tokenTestPayloadText(user string, expiry string) string {
	fields := [4]string{"v1", user, expiry, ""}
	return strings.Join(fields[:4:4], "\n")
}

func tokenTestSuffix(value string, suffix string) string {
	parts := [2]string{value, suffix}
	return strings.Join(parts[:2:2], "")
}

func tokenTestSameResult(left AuthTokenResult, right AuthTokenResult) bool {
	return left.Value == right.Value && left.Error == right.Error
}

func tokenTestExpectedIssue(test *testing.T, secret []byte, payload string) string {
	test.Helper()
	got := tokenOracleTestIssue(secret, payload)
	want := tokenOracle.Issue(secret, payload)
	if got != want {
		arguments := [3]any{payload, got, want}
		test.Fatalf("token oracle issue %q: got %q, want %q", arguments[:3:3]...)
	}
	return got
}

func tokenTestExpectedVerify(test *testing.T, secret []byte, value string, now int64) AuthTokenResult {
	test.Helper()
	got := tokenOracleTestVerify(secret, value, now)
	want := tokenTestReleasedVerifyRaw(secret, value, int64(now))
	if !tokenTestSameResult(got, want) {
		arguments := [4]any{value, now, got, want}
		test.Fatalf("token oracle verify %q at %d: got %#v, want %#v", arguments[:4:4]...)
	}
	return got
}

func tokenTestCheckFuzzInput(test *testing.T, value string) {
	secret := []byte("test token key")
	got := TokenVerifyAuthToken(secret, value, 0)
	want := tokenTestExpectedVerify(test, secret, value, 0)
	if !tokenTestSameResult(got, want) {
		arguments := [3]any{value, got, want}
		test.Fatalf("verify %q: got %#v, want %#v", arguments[:3:3]...)
	}
}

func tokenTestTokensPreserveWireBytesAndAuthentication(test *testing.T) {
	user := strings.Repeat("a", 64)
	sizes := TokenTestTable0
	expiries := [6]int64{(-9223372036854775807 - 1), -1, 0, 1, 1790709000, 9223372036854775807}
	for _, size := range sizes[:8:8][:] {
		secret := make([]byte, int(size))
		var index int64 = 0
		for index < int64(len(secret)) {
			secret[index] = uint8((index * 29))
			index++
		}
		for _, expiry := range expiries[:6:6][:] {
			payload := tokenTestPayload(user, expiry)
			legacy := tokenTestExpectedIssue(test, secret, payload)
			clocks := [4]int64{expiry, 0, 1790709000, 9223372036854775807}
			for _, now := range clocks[:4:4][:] {
				gotResult := TokenVerifyAuthToken(secret, legacy, now)
				wantResult := tokenTestExpectedVerify(test, secret, legacy, now)
				if !tokenTestSameResult(gotResult, wantResult) {
					arguments := [5]any{size, expiry, now, gotResult, wantResult}
					test.Fatalf("legacy verify key=%d expiry=%d now=%d: got %#v, want %#v", arguments[:5:5]...)
				}
			}
		}
		issued := TokenIssueAuthToken(secret, user, 1790709000)
		renewed := TokenIssueAuthToken(secret, user, 1790709000)
		metadata := TokenInspectAuthToken(secret, issued.Value)
		if issued.Error != "" || renewed.Error != "" || issued.Value == renewed.Value || metadata.Error != "" || metadata.Value.Version != "v2" || metadata.Value.UserID != user || len(metadata.Value.SessionID) != 64 || metadata.Value.ExpiresAt != 1790709000 {
			arguments := [4]any{size, issued, renewed, metadata}
			test.Fatalf("issue key=%d: got %#v, %#v, %#v", arguments[:4:4]...)
		}
	}
	secret := []byte("stable test secret")
	var payloads [13]string
	payloads[0] = ""
	payloads[1] = "v1\n"
	payload := tokenTestPayload(user, 1)
	fullPayload := tokenTestPayload(user, 1)
	payloads[2] = payload[0:(int64(len(fullPayload)) - 1)]
	payloads[3] = tokenTestSuffix("v2\n", tokenTestSuffix(user, "\n1\n"))
	payloads[4] = tokenTestPayload(strings.Repeat("A", 64), 1)
	payloads[5] = "v1\nshort\n1\n"
	payloads[6] = tokenTestPayloadText(user, "+1")
	payloads[7] = tokenTestPayloadText(user, "01")
	payloads[8] = tokenTestPayloadText(user, " 1")
	payloads[9] = tokenTestPayloadText(user, "1_0")
	payloads[10] = tokenTestPayloadText(user, "9223372036854775808")
	payloads[11] = tokenTestPayloadText(user, "-9223372036854775809")
	payloads[12] = tokenTestSuffix(tokenTestPayload(user, 1), "extra\nfields")
	clocks := TokenTestTable1
	for _, payload := range payloads[:13:13][:] {
		value := tokenTestExpectedIssue(test, secret, payload)
		for _, now := range clocks[:3:3][:] {
			got := TokenVerifyAuthToken(secret, value, now)
			want := tokenTestExpectedVerify(test, secret, value, now)
			if !tokenTestSameResult(got, want) {
				arguments := [4]any{payload, now, got, want}
				test.Fatalf("authenticated payload %q at %d: got %#v, want %#v", arguments[:4:4]...)
			}
		}
	}
	valid := tokenTestExpectedIssue(test,
		secret,
		tokenTestPayload(user, 1))
	var malformed [7]string
	malformed[0] = ""
	malformed[1] = "."
	malformed[2] = "..."
	malformed[3] = "!.!"
	malformed[4] = tokenTestSuffix(valid, ".")
	malformed[5] = valid[:(int64(len(valid)) - 1)]
	malformed[6] = tokenTestSuffix(valid, "=")
	for _, value := range malformed[:7:7][:] {
		got := TokenVerifyAuthToken(secret, value, 0)
		want := tokenTestExpectedVerify(test, secret, value, 0)
		if !tokenTestSameResult(got, want) {
			arguments := [3]any{value, got, want}
			test.Fatalf("malformed token %q: got %#v, want %#v", arguments[:3:3]...)
		}
	}
	wrongKey := TokenVerifyAuthToken([]byte("wrong secret"), valid, 0)
	if wrongKey.Error != "invalid token signature" {
		arguments := [1]any{wrongKey}
		test.Fatalf("wrong key accepted: %#v", arguments[:1:1]...)
	}
	var emptySecret []byte
	emptyKey := TokenIssueAuthToken(emptySecret, user, 1)
	if emptyKey.Error != "invalid token input" {
		arguments := [1]any{emptyKey}
		test.Fatalf("empty key accepted: %#v", arguments[:1:1]...)
	}
	invalidUser := TokenIssueAuthToken(secret, "invalid", 1)
	if invalidUser.Error != "invalid token input" {
		arguments := [1]any{invalidUser}
		test.Fatalf("invalid user accepted: %#v", arguments[:1:1]...)
	}
}

func TestContractTokensPreserveWireBytesAndAuthentication(t *testing.T) {
	tokenTestTokensPreserveWireBytesAndAuthentication(t)
}

func tokenTestTokenVerification(fuzzer *testing.F) {
	secret := []byte("test token key")
	user := strings.Repeat("a", 64)
	fuzzer.Add(tokenOracleTestIssue(secret, tokenTestPayload(user, 1)))
	fuzzer.Add("invalid")
	fuzzer.Fuzz(tokenTestCheckFuzzInput)
}

func FuzzContractTokenVerification(t *testing.F) {
	tokenTestTokenVerification(t)
}

var TokenTestTable0 = [8]int{1, 16, 32, 63, 64, 65, 128, 256}

var TokenTestTable1 = [3]int64{0, 1, 2}
