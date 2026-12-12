package transport

import (
	"encoding/hex"
	"math/rand"
	"regexp"
	"strings"
	"testing"

	"mesh/internal/wire"
	binaryFieldOracle "mesh/testdata/binary_field_oracle"
)

type RegressionRandom = rand.Rand

type RegressionRandomSource = rand.Source

type RegressionReadResult struct {
	Count int
	Error error
}

type IdentifierValidator func(string) bool

type IdentifierCase struct {
	Pattern string
	Valid   IdentifierValidator
}

type IdentifierPattern = regexp.Regexp

func wireRegressionReadRaw(source *RegressionRandom, value []byte) RegressionReadResult {
	var result RegressionReadResult
	result.Count, result.Error = source.Read(value)
	return result
}

func wireRegressionValidateRaw(validator IdentifierValidator, value string) bool {
	return validator(value)
}

func wireRegressionReleasedDecodeRaw(value string) wire.BinaryField {
	var result wire.BinaryField
	result.Value, result.Error = binaryFieldOracle.Decode(value)
	return result
}

func wireRegressionCheckBinaryField(test *testing.T, input string) {
	test.Helper()
	expected := binaryFieldOracleTestDecode(input)
	released := wireRegressionReleasedDecodeRaw(input)
	if expected.Value != released.Value || expected.Error != released.Error {
		arguments := [3]any{input, expected, released}
		test.Fatalf("binary oracle %q: got %#v, want %#v", arguments[:3:3]...)
	}
	got := wire.DecodeBinaryField(input)
	if expected.Error != "" {
		if got.Error != expected.Error || got.Value != "" {
			arguments := [3]any{input, got, expected.Error}
			test.Fatalf("decode %q: got %#v, want error %q", arguments[:3:3]...)
		}
		return
	}
	if got.Error != "" || got.Value != expected.Value {
		var arguments [3]any
		arguments[0] = input
		arguments[1] = got
		arguments[2] = []byte(expected.Value)
		test.Fatalf("decode %q: got %#v, want %x", arguments[:3:3]...)
	}
}

func wireRegressionBinaryFieldMatchesReleasedCodec(test *testing.T) {
	invalidUTF8 := WireRegressionTable0
	var inputs [29]string
	inputs[0] = ""
	inputs[1] = " \t\n"
	inputs[2] = "00ff"
	inputs[3] = "ABCDEF"
	inputs[4] = "a"
	inputs[5] = "ab"
	inputs[6] = "abc"
	inputs[7] = "abcd"
	inputs[8] = "abcde"
	inputs[9] = "Zg=="
	inputs[10] = "Zg"
	inputs[11] = "Zm8="
	inputs[12] = "Zm8"
	inputs[13] = "Zm9v"
	inputs[14] = "Zh=="
	inputs[15] = "Zm9="
	inputs[16] = "Z\r\ng==\r\n"
	inputs[17] = "Zg="
	inputs[18] = "Zg==="
	inputs[19] = "Zg==Zg=="
	inputs[20] = "===="
	inputs[21] = "Z==="
	inputs[22] = "-_8="
	inputs[23] = "-_8"
	inputs[24] = "+/8="
	inputs[25] = "+/8"
	inputs[26] = " Zg== "
	inputs[27] = "Zm 9v"
	inputs[28] = string(invalidUTF8[:1:1])
	for _, input := range inputs[:29:29][:] {
		wireRegressionCheckBinaryField(test, input)
	}
	source := rand.New(rand.NewSource(int64(20260929)))
	var length int64 = 1
	for length <= 2560 {
		bytes := make([]byte, int(length))
		read := wireRegressionReadRaw(source, bytes)
		if read.Error != nil {
			arguments := [1]any{read.Error}
			test.Fatalf("%v", arguments[:1:1]...)
		}
		encodedHex := hex.EncodeToString(bytes)
		wireRegressionCheckBinaryField(test, encodedHex)
		wireRegressionCheckBinaryField(test,
			strings.ToUpper(encodedHex))
		var encodings [3]string
		encodings[0] = binaryFieldOracleTestEncodeStandard(bytes)
		encodings[1] = binaryFieldOracleTestEncodeRawStandard(bytes)
		encodings[2] = binaryFieldOracleTestEncodeURL(bytes)
		for _, encoded := range encodings[:3:3][:] {
			wireRegressionCheckBinaryField(test, encoded)
			wrapped := [3]string{" ", encoded, " "}
			wireRegressionCheckBinaryField(test,
				strings.Join(wrapped[:3:3], ""))
			split := [3]string{encoded[:(int64(len(encoded)) / 2)], "\r\n", encoded[(int64(len(encoded)) / 2):]}
			wireRegressionCheckBinaryField(test,
				strings.Join(split[:3:3], ""))
		}
		length += 17
	}
	alphabet := "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/-_=\r\n! "
	var sample int64 = 0
	for sample < 20000 {
		bytes := make([]byte, int(source.Intn(40)))
		var index int64 = 0
		for index < int64(len(bytes)) {
			bytes[index] = alphabet[source.Intn(len(alphabet))]
			index++
		}
		wireRegressionCheckBinaryField(test, string(bytes))
		sample++
	}
}

func TestContractBinaryFieldMatchesReleasedCodec(t *testing.T) {
	wireRegressionBinaryFieldMatchesReleasedCodec(t)
}

func wireRegressionBinaryField(fuzzer *testing.F) {
	inputs := [5]string{"00ff", "Zg==", "-_8=", "Zg===", " Zm9v "}
	for _, input := range inputs[:5:5][:] {
		fuzzer.Add(input)
	}
	fuzzer.Fuzz(wireRegressionCheckBinaryField)
}

func FuzzContractBinaryField(t *testing.F) {
	wireRegressionBinaryField(t)
}

func wireRegressionIdentifierGrammarMatchesReleasedPatterns(test *testing.T) {
	var cases [8]IdentifierCase
	cases[0] = IdentifierCase{Pattern: "^[0-9a-f]{64}$", Valid: wire.ValidUserID}
	cases[1] = IdentifierCase{Pattern: "^[A-Za-z0-9._:-]{8,128}$", Valid: wire.ValidClientID}
	cases[2] = IdentifierCase{Pattern: "^[A-Za-z0-9._:-]{4,128}$", Valid: wire.ValidResourceID}
	cases[3] = IdentifierCase{Pattern: "^[a-z0-9_]{4,32}$", Valid: wire.ValidAccountAlias}
	cases[4] = IdentifierCase{Pattern: "^[A-Za-z0-9._:-]{1,64}$", Valid: wire.ValidNamespace}
	cases[5] = IdentifierCase{Pattern: "^[A-Za-z0-9_:-]{1,64}$", Valid: wire.ValidNamespaceSegment}
	cases[6] = IdentifierCase{Pattern: "^v[1-9][0-9]{0,3}$", Valid: wire.ValidVersionSegment}
	cases[7] = IdentifierCase{Pattern: "^[A-Za-z0-9._:-]{1,160}$", Valid: wire.ValidEncryptedRecordID}
	initial := [12]string{"", "v0", "v1", "v001", "v9999", "v10000", "v123\n", "é", "a.b", "A_Z:-", ".", ".."}
	inputs := initial[:12:12]
	sizes := WireRegressionTable1
	characters := [10]string{"a", "A", "0", "f", "_", ".", ":", "-", " ", "\n"}
	for _, size := range sizes[:16:16][:] {
		for _, character := range characters[:10:10][:] {
			inputs = append(inputs,
				strings.Repeat(character, int(size)))
		}
	}
	for _, value := range cases[:8:8][:] {
		pattern := regexp.MustCompile(value.Pattern)
		for offsetIndex := int64(0); offsetIndex < int64(len(inputs)); offsetIndex++ {
			input := inputs[offsetIndex]
			got := wireRegressionValidateRaw(value.Valid, input)
			want := pattern.MatchString(input)
			if value.Pattern == "^[A-Za-z0-9._:-]{1,64}$" && (input == "." || input == "..") {
				want = false
			}
			if got != want {
				arguments := [4]any{value.Pattern, input, got, want}
				test.Fatalf("%s input %q: got %v, want %v", arguments[:4:4]...)
			}
		}
	}
}

func TestContractIdentifierGrammarMatchesReleasedPatterns(t *testing.T) {
	wireRegressionIdentifierGrammarMatchesReleasedPatterns(t)
}

func wireRegressionLogTextPreservesOtherBytes(test *testing.T) {
	invalidUTF8 := WireRegressionTable2
	var inputs [5]string
	inputs[0] = ""
	inputs[1] = "ordinary"
	inputs[2] = "\r\nentry\r\n"
	inputs[3] = "日\n本\r語"
	inputs[4] = string(invalidUTF8[:4:4])
	for _, input := range inputs[:5:5][:] {
		want := strings.ReplaceAll(strings.ReplaceAll(input, "\n", ""), "\r", "")
		got := LogText(input)
		if got != want {
			arguments := [3]any{input, got, want}
			test.Fatalf("sanitize %q: got %q, want %q", arguments[:3:3]...)
		}
	}
}

func TestContractLogTextPreservesOtherBytes(t *testing.T) {
	wireRegressionLogTextPreservesOtherBytes(t)
}

var WireRegressionTable0 = [1]uint8{255}

var WireRegressionTable1 = [16]int{1, 3, 4, 7, 8, 31, 32, 63, 64, 65, 127, 128, 129, 159, 160, 161}

var WireRegressionTable2 = [4]uint8{0, 255, 10, 9}
