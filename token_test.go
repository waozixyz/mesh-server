package main

import (
	"mesh/testdata/token_oracle"
	"strconv"
	"strings"
	"testing"
)

func tokenTestReleasedVerifyRaw(Secret []byte, Value string, Now int64) AuthTokenResult {
	var result AuthTokenResult
	result.Value, result.Error = token_oracle.Verify(Secret, Value, Now)
	return result
}

func tokenTestPayload(user string, expiry int64) string {
	var value_0 [4]string
	value_0[0] = "v1"
	value_0[1] = user
	value_0[2] = strconv.FormatInt(int64(expiry), 10)
	value_0[3] = ""
	fields := value_0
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

func tokenTestExpectedIssue(test *Test, secret []byte, payload string) string {
	test.Helper()
	got := tokenOracleTestIssue(secret, payload)
	want := token_oracle.Issue(secret, payload)
	if got != want {
		arguments := [3]any{payload, got, want}
		testingTestFatalf(test, "token oracle issue %q: got %q, want %q", arguments[:3:3])
	}
	return got
}

func tokenTestExpectedVerify(test *Test, secret []byte, value string, now int64) AuthTokenResult {
	test.Helper()
	got := tokenOracleTestVerify(secret, value, now)
	want := tokenTestReleasedVerifyRaw(secret, value, int64(now))
	if !tokenTestSameResult(got, want) {
		arguments := [4]any{value, now, got, want}
		testingTestFatalf(test, "token oracle verify %q at %d: got %#v, want %#v", arguments[:4:4])
	}
	return got
}

func tokenTestCheckFuzzInput(test *Test, value string) {
	secret := []byte("test token key")
	got := tokenVerifyAuthToken(secret, value, 0)
	want := tokenTestExpectedVerify(test, secret, value, 0)
	if !tokenTestSameResult(got, want) {
		arguments := [3]any{value, got, want}
		testingTestFatalf(test, "verify %q: got %#v, want %#v", arguments[:3:3])
	}
}

func tokenTestTokensPreserveWireBytesAndAuthentication(test *Test) {
	user := strings.Repeat("a", 64)
	sizes := TokenTestTable0
	expiries := [6]int64{(-9223372036854775807 - 1), -1, 0, 1, 1790709000, 9223372036854775807}
	{
		value_1 := sizes[:8:8][:]
		loop_view_3 := value_1[:len(value_1):len(value_1)]
		loop_count_3 := int64(len(loop_view_3))
		var loop_cursor_3 int64 = 0
		for loop_cursor_3 < loop_count_3 {
			loop_index_3 := loop_cursor_3
			size := loop_view_3[loop_index_3]
			secret := make([]byte, int(size))
			var index int64 = 0
			for index < int64(len(secret)) {
				secret[index] = uint8((index * 29))
				index++
			}
			{
				value_3 := expiries[:6:6][:]
				loop_view_10 := value_3[:len(value_3):len(value_3)]
				loop_count_10 := int64(len(loop_view_10))
				var loop_cursor_10 int64 = 0
				for loop_cursor_10 < loop_count_10 {
					loop_index_10 := loop_cursor_10
					expiry := loop_view_10[loop_index_10]
					payload := tokenTestPayload(user, expiry)
					legacy := tokenTestExpectedIssue(test, secret, payload)
					clocks := [4]int64{expiry, 0, 1790709000, 9223372036854775807}
					{
						value_5 := clocks[:4:4][:]
						loop_view_14 := value_5[:len(value_5):len(value_5)]
						loop_count_14 := int64(len(loop_view_14))
						var loop_cursor_14 int64 = 0
						for loop_cursor_14 < loop_count_14 {
							loop_index_14 := loop_cursor_14
							now := loop_view_14[loop_index_14]
							gotResult := tokenVerifyAuthToken(secret, legacy, now)
							wantResult := tokenTestExpectedVerify(test, secret, legacy, now)
							if !tokenTestSameResult(gotResult, wantResult) {
								arguments := [5]any{size, expiry, now, gotResult, wantResult}
								testingTestFatalf(test, "legacy verify key=%d expiry=%d now=%d: got %#v, want %#v", arguments[:5:5])
							}
							loop_cursor_14++
						}
					}
					loop_cursor_10++
				}
			}
			issued := tokenIssueAuthToken(secret, user, 1790709000)
			renewed := tokenIssueAuthToken(secret, user, 1790709000)
			metadata := tokenInspectAuthToken(secret, issued.Value)
			if issued.Error != "" || renewed.Error != "" || issued.Value == renewed.Value || metadata.Error != "" || metadata.Value.Version != "v2" || metadata.Value.UserID != user || len(metadata.Value.SessionID) != 64 || metadata.Value.ExpiresAt != 1790709000 {
				arguments := [4]any{size, issued, renewed, metadata}
				testingTestFatalf(test, "issue key=%d: got %#v, %#v, %#v", arguments[:4:4])
			}
			loop_cursor_3++
		}
	}
	secret := []byte("stable test secret")
	var value_11 [13]string
	value_11[0] = ""
	value_11[1] = "v1\n"
	value_13 := tokenTestPayload(user, 1)
	value_14 := tokenTestPayload(user, 1)
	value_11[2] = value_13[0:(int64(len(value_14)) - 1)]
	value_11[3] = tokenTestSuffix("v2\n", tokenTestSuffix(user, "\n1\n"))
	value_11[4] = tokenTestPayload(strings.Repeat("A", 64), 1)
	value_11[5] = "v1\nshort\n1\n"
	value_11[6] = tokenTestPayloadText(user, "+1")
	value_11[7] = tokenTestPayloadText(user, "01")
	value_11[8] = tokenTestPayloadText(user, " 1")
	value_11[9] = tokenTestPayloadText(user, "1_0")
	value_11[10] = tokenTestPayloadText(user, "9223372036854775808")
	value_11[11] = tokenTestPayloadText(user, "-9223372036854775809")
	value_11[12] = tokenTestSuffix(tokenTestPayload(user, 1), "extra\nfields")
	payloads := value_11
	clocks := TokenTestTable1
	{
		value_24 := payloads[:13:13][:]
		loop_view_34 := value_24[:len(value_24):len(value_24)]
		loop_count_34 := int64(len(loop_view_34))
		var loop_cursor_34 int64 = 0
		for loop_cursor_34 < loop_count_34 {
			loop_index_34 := loop_cursor_34
			payload := loop_view_34[loop_index_34]
			value := tokenTestExpectedIssue(test, secret, payload)
			{
				value_25 := clocks[:3:3][:]
				loop_view_36 := value_25[:len(value_25):len(value_25)]
				loop_count_36 := int64(len(loop_view_36))
				var loop_cursor_36 int64 = 0
				for loop_cursor_36 < loop_count_36 {
					loop_index_36 := loop_cursor_36
					now := loop_view_36[loop_index_36]
					got := tokenVerifyAuthToken(secret, value, now)
					want := tokenTestExpectedVerify(test, secret, value, now)
					if !tokenTestSameResult(got, want) {
						arguments := [4]any{payload, now, got, want}
						testingTestFatalf(test, "authenticated payload %q at %d: got %#v, want %#v", arguments[:4:4])
					}
					loop_cursor_36++
				}
			}
			loop_cursor_34++
		}
	}
	valid := tokenTestExpectedIssue(test,
		secret,
		tokenTestPayload(user, 1))
	var value_30 [7]string
	value_30[0] = ""
	value_30[1] = "."
	value_30[2] = "..."
	value_30[3] = "!.!"
	value_30[4] = tokenTestSuffix(valid, ".")
	value_30[5] = valid[:(int64(len(valid)) - 1)]
	value_30[6] = tokenTestSuffix(valid, "=")
	malformed := value_30
	{
		value_33 := malformed[:7:7][:]
		loop_view_47 := value_33[:len(value_33):len(value_33)]
		loop_count_47 := int64(len(loop_view_47))
		var loop_cursor_47 int64 = 0
		for loop_cursor_47 < loop_count_47 {
			loop_index_47 := loop_cursor_47
			value := loop_view_47[loop_index_47]
			got := tokenVerifyAuthToken(secret, value, 0)
			want := tokenTestExpectedVerify(test, secret, value, 0)
			if !tokenTestSameResult(got, want) {
				arguments := [3]any{value, got, want}
				testingTestFatalf(test, "malformed token %q: got %#v, want %#v", arguments[:3:3])
			}
			loop_cursor_47++
		}
	}
	wrongKey := tokenVerifyAuthToken([]byte("wrong secret"), valid, 0)
	if wrongKey.Error != "invalid token signature" {
		arguments := [1]any{wrongKey}
		testingTestFatalf(test, "wrong key accepted: %#v", arguments[:1:1])
	}
	var emptySecret []byte
	emptyKey := tokenIssueAuthToken(emptySecret, user, 1)
	if emptyKey.Error != "invalid token input" {
		arguments := [1]any{emptyKey}
		testingTestFatalf(test, "empty key accepted: %#v", arguments[:1:1])
	}
	invalidUser := tokenIssueAuthToken(secret, "invalid", 1)
	if invalidUser.Error != "invalid token input" {
		arguments := [1]any{invalidUser}
		testingTestFatalf(test, "invalid user accepted: %#v", arguments[:1:1])
	}
}

func TestContractTokensPreserveWireBytesAndAuthentication(export_arg_0 *testing.T) {
	tokenTestTokensPreserveWireBytesAndAuthentication(export_arg_0)
}

func tokenTestTokenVerification(fuzzer *Fuzzer) {
	secret := []byte("test token key")
	user := strings.Repeat("a", 64)
	testingTestAddString(fuzzer, tokenOracleTestIssue(secret, tokenTestPayload(user, 1)))
	testingTestAddString(fuzzer, "invalid")
	testingTestFuzzString(fuzzer, tokenTestCheckFuzzInput)
}

func FuzzContractTokenVerification(export_arg_0 *testing.F) {
	tokenTestTokenVerification(export_arg_0)
}

var TokenTestTable0 = [8]int{1, 16, 32, 63, 64, 65, 128, 256}

var TokenTestTable1 = [3]int64{0, 1, 2}
