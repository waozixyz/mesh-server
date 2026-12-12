package main

import (
	"encoding/hex"
	"math/rand"
	"mesh/testdata/binary_field_oracle"
	"regexp"
	"strings"
	"testing"
)

type RegressionRandom = rand.Rand

type RegressionRandomSource = rand.Source

type RegressionReadResult struct {
	Count int
	Error Error
}

type IdentifierValidator func(string) bool

type IdentifierCase struct {
	Pattern string
	Valid   IdentifierValidator
}

type IdentifierPattern = regexp.Regexp

func wireRegressionReadRaw(Source *RegressionRandom, Value []byte) RegressionReadResult {
	var result RegressionReadResult
	result.Count, result.Error = Source.Read(Value)
	return result
}

func wireRegressionValidateRaw(Validator IdentifierValidator, Value string) bool {
	return Validator(Value)
}

func wireRegressionReleasedDecodeRaw(Value string) BinaryField {
	var result BinaryField
	result.Value, result.Error = binary_field_oracle.Decode(Value)
	return result
}

func wireRegressionCheckBinaryField(test *Test, input string) {
	test.Helper()
	expected := binaryFieldOracleTestDecode(input)
	released := wireRegressionReleasedDecodeRaw(input)
	if expected.Value != released.Value || expected.Error != released.Error {
		arguments := [3]any{input, expected, released}
		testingTestFatalf(test, "binary oracle %q: got %#v, want %#v", arguments[:3:3])
	}
	got := codecDecodeBinaryField(input)
	if expected.Error != "" {
		if got.Error != expected.Error || got.Value != "" {
			arguments := [3]any{input, got, expected.Error}
			testingTestFatalf(test, "decode %q: got %#v, want error %q", arguments[:3:3])
		}
		return
	}
	if got.Error != "" || got.Value != expected.Value {
		var value_2 [3]any
		value_2[0] = input
		value_2[1] = got
		value_2[2] = []byte(expected.Value)
		arguments := value_2
		testingTestFatalf(test, "decode %q: got %#v, want %x", arguments[:3:3])
	}
}

func wireRegressionBinaryFieldMatchesReleasedCodec(test *Test) {
	invalidUTF8 := WireRegressionTable0
	var value_0 [29]string
	value_0[0] = ""
	value_0[1] = " \t\n"
	value_0[2] = "00ff"
	value_0[3] = "ABCDEF"
	value_0[4] = "a"
	value_0[5] = "ab"
	value_0[6] = "abc"
	value_0[7] = "abcd"
	value_0[8] = "abcde"
	value_0[9] = "Zg=="
	value_0[10] = "Zg"
	value_0[11] = "Zm8="
	value_0[12] = "Zm8"
	value_0[13] = "Zm9v"
	value_0[14] = "Zh=="
	value_0[15] = "Zm9="
	value_0[16] = "Z\r\ng==\r\n"
	value_0[17] = "Zg="
	value_0[18] = "Zg==="
	value_0[19] = "Zg==Zg=="
	value_0[20] = "===="
	value_0[21] = "Z==="
	value_0[22] = "-_8="
	value_0[23] = "-_8"
	value_0[24] = "+/8="
	value_0[25] = "+/8"
	value_0[26] = " Zg== "
	value_0[27] = "Zm 9v"
	value_0[28] = string(invalidUTF8[:1:1])
	inputs := value_0
	{
		value_2 := inputs[:29:29][:]
		loop_view_2 := value_2[:len(value_2):len(value_2)]
		loop_count_2 := int64(len(loop_view_2))
		var loop_cursor_2 int64 = 0
		for loop_cursor_2 < loop_count_2 {
			loop_index_2 := loop_cursor_2
			input := loop_view_2[loop_index_2]
			wireRegressionCheckBinaryField(test, input)
			loop_cursor_2++
		}
	}
	source := rand.New(rand.NewSource(int64(20260929)))
	var length int64 = 1
	for length <= 2560 {
		bytes := make([]byte, int(length))
		read := wireRegressionReadRaw(source, bytes)
		if read.Error != nil {
			arguments := [1]any{read.Error}
			testingTestFatalf(test, "%v", arguments[:1:1])
		}
		encodedHex := hex.EncodeToString(bytes)
		wireRegressionCheckBinaryField(test, encodedHex)
		wireRegressionCheckBinaryField(test,
			strings.ToUpper(encodedHex))
		var value_5 [3]string
		value_5[0] = binaryFieldOracleTestEncodeStandard(bytes)
		value_5[1] = binaryFieldOracleTestEncodeRawStandard(bytes)
		value_5[2] = binaryFieldOracleTestEncodeURL(bytes)
		encodings := value_5
		{
			value_9 := encodings[:3:3][:]
			loop_view_18 := value_9[:len(value_9):len(value_9)]
			loop_count_18 := int64(len(loop_view_18))
			var loop_cursor_18 int64 = 0
			for loop_cursor_18 < loop_count_18 {
				loop_index_18 := loop_cursor_18
				encoded := loop_view_18[loop_index_18]
				wireRegressionCheckBinaryField(test, encoded)
				wrapped := [3]string{" ", encoded, " "}
				wireRegressionCheckBinaryField(test,
					strings.Join(wrapped[:3:3], ""))
				split := [3]string{encoded[:(int64(len(encoded)) / 2)], "\r\n", encoded[(int64(len(encoded)) / 2):]}
				wireRegressionCheckBinaryField(test,
					strings.Join(split[:3:3], ""))
				loop_cursor_18++
			}
		}
		length += 17
	}
	alphabet := "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/-_=\r\n! "
	var sample int64 = 0
	for sample < 20000 {
		bytes := make([]byte, int(source.Intn(40)))
		var index int64 = 0
		for index < int64(len(bytes)) {
			value_14 := &(bytes[index])
			(*value_14) = alphabet[source.Intn(len(alphabet))]
			index++
		}
		wireRegressionCheckBinaryField(test, string(bytes))
		sample++
	}
}

func TestContractBinaryFieldMatchesReleasedCodec(export_arg_0 *testing.T) {
	wireRegressionBinaryFieldMatchesReleasedCodec(export_arg_0)
}

func wireRegressionBinaryField(fuzzer *Fuzzer) {
	inputs := [5]string{"00ff", "Zg==", "-_8=", "Zg===", " Zm9v "}
	{
		value_1 := inputs[:5:5][:]
		loop_view_1 := value_1[:len(value_1):len(value_1)]
		loop_count_1 := int64(len(loop_view_1))
		var loop_cursor_1 int64 = 0
		for loop_cursor_1 < loop_count_1 {
			loop_index_1 := loop_cursor_1
			input := loop_view_1[loop_index_1]
			testingTestAddString(fuzzer, input)
			loop_cursor_1++
		}
	}
	testingTestFuzzString(fuzzer, wireRegressionCheckBinaryField)
}

func FuzzContractBinaryField(export_arg_0 *testing.F) {
	wireRegressionBinaryField(export_arg_0)
}

func wireRegressionIdentifierGrammarMatchesReleasedPatterns(test *Test) {
	var value_0 [8]IdentifierCase
	value_0[0] = IdentifierCase{Pattern: "^[0-9a-f]{64}$", Valid: identityValidUserID}
	value_0[1] = IdentifierCase{Pattern: "^[A-Za-z0-9._:-]{8,128}$", Valid: identityValidClientID}
	value_0[2] = IdentifierCase{Pattern: "^[A-Za-z0-9._:-]{4,128}$", Valid: identityValidResourceID}
	value_0[3] = IdentifierCase{Pattern: "^[a-z0-9_]{4,32}$", Valid: identityValidAccountAlias}
	value_0[4] = IdentifierCase{Pattern: "^[A-Za-z0-9._:-]{1,64}$", Valid: identityValidNamespace}
	value_0[5] = IdentifierCase{Pattern: "^[A-Za-z0-9_:-]{1,64}$", Valid: identityValidNamespaceSegment}
	value_0[6] = IdentifierCase{Pattern: "^v[1-9][0-9]{0,3}$", Valid: identityValidVersionSegment}
	value_0[7] = IdentifierCase{Pattern: "^[A-Za-z0-9._:-]{1,160}$", Valid: identityValidEncryptedRecordID}
	cases := value_0
	initial := [12]string{"", "v0", "v1", "v001", "v9999", "v10000", "v123\n", "é", "a.b", "A_Z:-", ".", ".."}
	inputs := initial[:12:12]
	sizes := WireRegressionTable1
	characters := [10]string{"a", "A", "0", "f", "_", ".", ":", "-", " ", "\n"}
	{
		value_5 := sizes[:16:16][:]
		loop_view_5 := value_5[:len(value_5):len(value_5)]
		loop_count_5 := int64(len(loop_view_5))
		var loop_cursor_5 int64 = 0
		for loop_cursor_5 < loop_count_5 {
			loop_index_5 := loop_cursor_5
			size := loop_view_5[loop_index_5]
			{
				value_6 := characters[:10:10][:]
				loop_view_6 := value_6[:len(value_6):len(value_6)]
				loop_count_6 := int64(len(loop_view_6))
				var loop_cursor_6 int64 = 0
				for loop_cursor_6 < loop_count_6 {
					loop_index_6 := loop_cursor_6
					character := loop_view_6[loop_index_6]
					inputs = append(inputs,
						strings.Repeat(character, int(size)))
					loop_cursor_6++
				}
			}
			loop_cursor_5++
		}
	}
	{
		value_8 := cases[:8:8][:]
		loop_view_10 := value_8[:len(value_8):len(value_8)]
		loop_count_10 := int64(len(loop_view_10))
		var loop_cursor_10 int64 = 0
		for loop_cursor_10 < loop_count_10 {
			loop_index_10 := loop_cursor_10
			value := loop_view_10[loop_index_10]
			it_index := loop_index_10
			_ = it_index
			pattern := regexp.MustCompile(value.Pattern)
			for it_index := int64(0); it_index < int64(len(inputs)); it_index++ {
				input := inputs[it_index]
				got := wireRegressionValidateRaw(value.Valid, input)
				want := pattern.MatchString(input)
				if value.Pattern == "^[A-Za-z0-9._:-]{1,64}$" && (input == "." || input == "..") {
					want = false
				}
				if got != want {
					arguments := [4]any{value.Pattern, input, got, want}
					testingTestFatalf(test, "%s input %q: got %v, want %v", arguments[:4:4])
				}
			}
			loop_cursor_10++
		}
	}
}

func TestContractIdentifierGrammarMatchesReleasedPatterns(export_arg_0 *testing.T) {
	wireRegressionIdentifierGrammarMatchesReleasedPatterns(export_arg_0)
}

func wireRegressionLogTextPreservesOtherBytes(test *Test) {
	invalidUTF8 := WireRegressionTable2
	var value_0 [5]string
	value_0[0] = ""
	value_0[1] = "ordinary"
	value_0[2] = "\r\nentry\r\n"
	value_0[3] = "日\n本\r語"
	value_0[4] = string(invalidUTF8[:4:4])
	inputs := value_0
	{
		value_2 := inputs[:5:5][:]
		loop_view_2 := value_2[:len(value_2):len(value_2)]
		loop_count_2 := int64(len(loop_view_2))
		var loop_cursor_2 int64 = 0
		for loop_cursor_2 < loop_count_2 {
			loop_index_2 := loop_cursor_2
			input := loop_view_2[loop_index_2]
			want := strings.ReplaceAll(strings.ReplaceAll(input, "\n", ""), "\r", "")
			got := logSafetyLogText(input)
			if got != want {
				arguments := [3]any{input, got, want}
				testingTestFatalf(test, "sanitize %q: got %q, want %q", arguments[:3:3])
			}
			loop_cursor_2++
		}
	}
}

func TestContractLogTextPreservesOtherBytes(export_arg_0 *testing.T) {
	wireRegressionLogTextPreservesOtherBytes(export_arg_0)
}

var WireRegressionTable0 = [1]uint8{255}

var WireRegressionTable1 = [16]int{1, 3, 4, 7, 8, 31, 32, 63, 64, 65, 127, 128, 129, 159, 160, 161}

var WireRegressionTable2 = [4]uint8{0, 255, 10, 9}
