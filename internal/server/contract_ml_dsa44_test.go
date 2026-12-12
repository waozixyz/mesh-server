package server

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"

	"mesh/internal/authn"
	"mesh/internal/wire"
)

type cryptoRequest struct {
	Operation  string
	PublicKey  []byte
	PrivateKey []byte
	Message    []byte
	Signature  []byte
}

type cryptoResponse struct {
	Available    bool
	Verified     bool
	Signature    []byte
	PublicKey    []byte
	PrivateKey   []byte
	Error        string
	ErrorIsExact bool
}

type mlDsa44OfficialVectorSource struct {
	URL    string
	Commit string
	SHA256 string
}

type mlDsa44OfficialVector struct {
	TcID    int
	Comment string
	Flags   []string
	Result  string
	Msg     string
	Sig     string
}

type mlDsa44OfficialVectorGroup struct {
	PublicKey string
	Tests     []mlDsa44OfficialVector
}

type mlDsa44OfficialVectors struct {
	Source     mlDsa44OfficialVectorSource
	TestGroups []mlDsa44OfficialVectorGroup
}

func cryptoEnvironment(t *testing.T) []string {
	t.Helper()
	environment := make([]string, 0, len(os.Environ()))
	for _, value := range os.Environ() {
		name, _, _ := bytes.Cut([]byte(value), []byte("="))
		if string(name) != "DISPLAY" && string(name) != "WAYLAND_DISPLAY" {
			environment = append(environment, value)
		}
	}
	return environment
}

func buildCryptoBaseline(t *testing.T, cgo string, extraEnvironment ...string) string {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "original-provider")
	command := exec.Command("go", "build", "-o", binary, "../../testdata/ml_dsa44")
	command.Env = append(cryptoEnvironment(t), "GOFLAGS=-mod=mod", "CGO_ENABLED="+cgo)
	command.Env = append(command.Env, extraEnvironment...)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("build independent provider: %v\n%s", err, output)
	}
	return binary
}

func runCryptoBaseline(t *testing.T, binary string, inputs []cryptoRequest, extraEnvironment ...string) []cryptoResponse {
	t.Helper()
	encoded, err := json.Marshal(inputs)
	if err != nil {
		t.Fatal(err)
	}
	command := exec.Command(binary)
	command.Env = append(cryptoEnvironment(t), extraEnvironment...)
	command.Stdin = bytes.NewReader(encoded)
	var diagnostics bytes.Buffer
	command.Stderr = &diagnostics
	output, err := command.Output()
	if err != nil {
		t.Fatalf("original provider: %v\n%s", err, &diagnostics)
	}
	var results []cryptoResponse
	if err := json.Unmarshal(output, &results); err != nil {
		t.Fatalf("original provider output: %v", err)
	}
	if len(results) != len(inputs) {
		t.Fatalf("provider returned %d results for %d inputs", len(results), len(inputs))
	}
	return results
}

func runServerCrypto(input cryptoRequest) cryptoResponse {
	var output cryptoResponse
	var err error
	switch input.Operation {
	case "new":
		result := mlDsa44New()
		output.Available = result.Value != nil && result.Value.Verify != nil
		err = result.Error
	case "verify":
		output.Verified = mlDsa44Verify(input.PublicKey, input.Message, input.Signature)
	case "sign":
		result := mlDsa44Sign(input.Message, input.PrivateKey)
		output.Signature = result.Value
		err = result.Error
	case "keypair":
		result := mlDsa44KeyPair()
		output.PublicKey, output.PrivateKey = result.PublicKey, result.PrivateKey
		err = result.Error
	default:
		panic("unknown crypto operation")
	}
	if err != nil {
		output.Error = err.Error()
		output.ErrorIsExact = err == authn.ErrVerifierUnavailable
	}
	return output
}

func TestContractMLDSA44NativeCompatibility(t *testing.T) {
	if !mlDsa44NativeAvailable() {
		t.Skip("requires liboqs")
	}
	baseline := buildCryptoBaseline(t, "1")
	pair := runCryptoBaseline(t, baseline, []cryptoRequest{{Operation: "keypair"}})[0]
	if pair.Error != "" || len(pair.PublicKey) != wire.MLDSA44PublicKeySize || len(pair.PrivateKey) != wire.MLDSA44PrivateKeySize {
		t.Fatal("original provider keypair failed")
	}
	generated := mlDsa44KeyPair()
	if generated.Error != nil || len(generated.PublicKey) != wire.MLDSA44PublicKeySize || len(generated.PrivateKey) != wire.MLDSA44PrivateKeySize {
		t.Fatal("Go keypair failed")
	}
	verifier := mlDsa44New()
	if verifier.Error != nil || verifier.Value == nil || verifier.Value.Verify == nil {
		t.Fatal("Go verifier creation failed")
	}
	random := rand.New(rand.NewSource(441312))
	for _, length := range []int{1, 2, 31, 255, 4096, 65536} {
		t.Run(strconv.Itoa(length), func(t *testing.T) {
			message := make([]byte, length)
			_, _ = random.Read(message)
			originalMessage, originalKey := bytes.Clone(message), bytes.Clone(pair.PrivateKey)
			signed := mlDsa44Sign(message, pair.PrivateKey)
			if signed.Error != nil || len(signed.Value) != wire.MLDSA44SignatureSize {
				t.Fatal("Go signing failed")
			}
			if !bytes.Equal(message, originalMessage) || !bytes.Equal(pair.PrivateKey, originalKey) {
				t.Fatal("signing changed caller input")
			}
			inputs := []cryptoRequest{
				{Operation: "verify", PublicKey: pair.PublicKey, Message: message, Signature: signed.Value},
				{Operation: "sign", PrivateKey: generated.PrivateKey, Message: message},
			}
			results := runCryptoBaseline(t, baseline, inputs)
			if !results[0].Verified || results[1].Error != "" || len(results[1].Signature) != wire.MLDSA44SignatureSize {
				t.Fatal("original provider rejected Go output")
			}
			if !mlDsa44Verify(generated.PublicKey, message, results[1].Signature) ||
				!verifier.Value.Verify(generated.PublicKey, message, results[1].Signature) {
				t.Fatal("Go rejected original provider output")
			}
			altered := bytes.Clone(signed.Value)
			altered[len(altered)/2] ^= 1
			checks := []cryptoRequest{
				{Operation: "verify", PublicKey: pair.PublicKey, Message: message, Signature: altered},
				{Operation: "verify", PublicKey: generated.PublicKey, Message: message, Signature: signed.Value},
			}
			for index, expected := range runCryptoBaseline(t, baseline, checks) {
				if actual := runServerCrypto(checks[index]); !reflect.DeepEqual(actual, expected) || actual.Verified {
					t.Fatal("tampered or different-account signature accepted")
				}
			}
		})
	}
	inputs := []cryptoRequest{{Operation: "new"}}
	for _, length := range []int{0, 1, wire.MLDSA44PrivateKeySize - 1, wire.MLDSA44PrivateKeySize + 1} {
		inputs = append(inputs, cryptoRequest{Operation: "sign", Message: []byte{1}, PrivateKey: make([]byte, length)})
	}
	inputs = append(inputs, cryptoRequest{Operation: "sign", PrivateKey: pair.PrivateKey})
	inputs = append(inputs, cryptoRequest{Operation: "sign", Message: []byte{}, PrivateKey: pair.PrivateKey})
	for _, length := range []int{0, 1, wire.MLDSA44PublicKeySize - 1, wire.MLDSA44PublicKeySize + 1} {
		inputs = append(inputs, cryptoRequest{Operation: "verify", PublicKey: make([]byte, length), Message: []byte{1}, Signature: make([]byte, wire.MLDSA44SignatureSize)})
	}
	for _, length := range []int{0, 1, wire.MLDSA44SignatureSize - 1, wire.MLDSA44SignatureSize + 1} {
		inputs = append(inputs, cryptoRequest{Operation: "verify", PublicKey: pair.PublicKey, Message: []byte{1}, Signature: make([]byte, length)})
	}
	inputs = append(inputs, cryptoRequest{Operation: "verify", PublicKey: pair.PublicKey, Signature: make([]byte, wire.MLDSA44SignatureSize)})
	for index, expected := range runCryptoBaseline(t, baseline, inputs) {
		if actual := runServerCrypto(inputs[index]); !reflect.DeepEqual(actual, expected) {
			t.Fatalf("validation case %d differs: actual=%+v expected=%+v", index, actual, expected)
		}
	}
}

func TestContractMLDSA44OfficialVectors(t *testing.T) {
	if !mlDsa44NativeAvailable() {
		t.Skip("requires liboqs")
	}

	encoded, err := os.ReadFile("../../testdata/ml_dsa44_wycheproof.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors mlDsa44OfficialVectors
	if err := json.Unmarshal(encoded, &vectors); err != nil {
		t.Fatal(err)
	}

	expectedSource := mlDsa44OfficialVectorSource{
		URL:    "https://raw.githubusercontent.com/C2SP/wycheproof/032b56abd1368843e4def50b4975032ec1ec7ba4/testvectors_v1/mldsa_44_verify_test.json",
		Commit: "032b56abd1368843e4def50b4975032ec1ec7ba4",
		SHA256: "fcf10f762855a8c3c6f847914a04803c61fba3bca94d0e43dd12541c05f1e22a",
	}
	if vectors.Source != expectedSource {
		t.Fatalf("official vector source changed: %+v", vectors.Source)
	}

	seenTestIDs := make([]int, 0, 5)
	for _, group := range vectors.TestGroups {
		publicKey, err := hex.DecodeString(group.PublicKey)
		if err != nil {
			t.Fatal(err)
		}
		for _, vector := range group.Tests {
			message, err := hex.DecodeString(vector.Msg)
			if err != nil {
				t.Fatal(err)
			}
			signature, err := hex.DecodeString(vector.Sig)
			if err != nil {
				t.Fatal(err)
			}
			if len(message) == 0 || len(signature) != wire.MLDSA44SignatureSize {
				t.Fatalf("test case %d has invalid input sizes", vector.TcID)
			}

			expected := vector.Result == "valid"
			actual := mlDsa44Verify(publicKey, message, signature)
			if actual != expected {
				t.Fatalf("test case %d verified=%v expected=%v flags=%v", vector.TcID, actual, expected, vector.Flags)
			}
			seenTestIDs = append(seenTestIDs, vector.TcID)
		}
	}
	if !reflect.DeepEqual(seenTestIDs, []int{1, 8, 15, 64, 65}) {
		t.Fatalf("selected official test cases changed: %v", seenTestIDs)
	}
}

func buildCryptoProcess(t *testing.T, extraEnvironment ...string) string {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "server-provider-tests")
	arguments := []string{"test", "-c", "-o", binary}
	command := exec.Command("go", append(arguments, ".")...)
	command.Env = append(cryptoEnvironment(t), "GOFLAGS=-mod=mod")
	command.Env = append(command.Env, extraEnvironment...)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("build provider process: %v\n%s", err, output)
	}
	return binary
}

func runCryptoProcess(t *testing.T, binary string, inputs []cryptoRequest, extraEnvironment ...string) []cryptoResponse {
	t.Helper()
	encoded, err := json.Marshal(inputs)
	if err != nil {
		t.Fatal(err)
	}
	command := exec.Command(binary, "-test.run=^TestContractMLDSA44ProviderProcess$")
	command.Env = append(cryptoEnvironment(t), "MESH_CRYPTO_PROVIDER_PROCESS=1")
	command.Env = append(command.Env, extraEnvironment...)
	command.Stdin = bytes.NewReader(encoded)
	var diagnostics bytes.Buffer
	command.Stderr = &diagnostics
	output, err := command.Output()
	if err != nil {
		t.Fatalf("Go provider process: %v\n%s", err, &diagnostics)
	}
	var results []cryptoResponse
	if err := json.Unmarshal(output, &results); err != nil {
		t.Fatalf("Go provider output: %v", err)
	}
	return results
}

func TestContractMLDSA44ProviderProcess(t *testing.T) {
	if os.Getenv("MESH_CRYPTO_PROVIDER_PROCESS") != "1" {
		t.Skip("isolated provider process")
	}
	var inputs []cryptoRequest
	if err := json.NewDecoder(os.Stdin).Decode(&inputs); err != nil {
		t.Fatal(err)
	}
	outputs := make([]cryptoResponse, len(inputs))
	for index, input := range inputs {
		outputs[index] = runServerCrypto(input)
	}
	if err := json.NewEncoder(os.Stdout).Encode(outputs); err != nil {
		t.Fatal(err)
	}
	os.Exit(0)
}

func TestContractMLDSA44NoCGO(t *testing.T) {
	baseline := buildCryptoBaseline(t, "0")
	provider := buildCryptoProcess(t, "CGO_ENABLED=0")
	inputs := []cryptoRequest{
		{Operation: "new"},
		{Operation: "keypair"},
		{Operation: "sign", Message: []byte{17}, PrivateKey: make([]byte, wire.MLDSA44PrivateKeySize)},
		{Operation: "sign"},
	}
	expected := runCryptoBaseline(t, baseline, inputs)
	actual := runCryptoProcess(t, provider, inputs)
	if !reflect.DeepEqual(actual, expected) {
		t.Fatal("no-cgo availability, nil results or native error identity changed")
	}
	for _, result := range actual {
		if result.Available || result.Error != authn.ErrVerifierUnavailable.Error() || !result.ErrorIsExact {
			t.Fatal("no-cgo path did not return the original unavailable error")
		}
	}
}

func TestContractMLDSA44LibraryFailures(t *testing.T) {
	if !mlDsa44NativeAvailable() {
		t.Skip("requires C header definitions")
	}
	library := t.TempDir()
	include, err := filepath.Abs("../../build/liboqs/install/include")
	if err != nil {
		t.Fatal(err)
	}
	object := filepath.Join(library, "stub.o")
	command := exec.Command("cc", "-I"+include, "-c", "../../testdata/ml_dsa44_stub/stub.c", "-o", object)
	command.Env = cryptoEnvironment(t)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("compile failure-injection library: %v\n%s", err, output)
	}
	command = exec.Command("ar", "rcs", filepath.Join(library, "liboqs.a"), object)
	command.Env = cryptoEnvironment(t)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("archive failure-injection library: %v\n%s", err, output)
	}
	link := "CGO_LDFLAGS=-L" + library + " -loqs"
	baseline := buildCryptoBaseline(t, "1", link)
	provider := buildCryptoProcess(t, "CGO_ENABLED=1", link)
	valid := cryptoRequest{
		Operation:  "verify",
		PublicKey:  bytes.Repeat([]byte{44}, wire.MLDSA44PublicKeySize),
		PrivateKey: bytes.Repeat([]byte{33}, wire.MLDSA44PrivateKeySize),
		Message:    bytes.Repeat([]byte{17}, 257),
		Signature:  bytes.Repeat([]byte{55}, wire.MLDSA44SignatureSize),
	}
	sign := valid
	sign.Operation = "sign"
	inputs := []cryptoRequest{{Operation: "new"}, {Operation: "keypair"}, sign, valid}
	invalidSign := sign
	invalidSign.PrivateKey = invalidSign.PrivateKey[:wire.MLDSA44PrivateKeySize-1]
	invalidMessage := sign
	invalidMessage.Message = nil
	invalidPublicKey := valid
	invalidPublicKey.PublicKey = valid.PublicKey[:wire.MLDSA44PublicKeySize-1]
	invalidSignature := valid
	invalidSignature.Signature = valid.Signature[:wire.MLDSA44SignatureSize-1]
	inputs = append(inputs, invalidSign, invalidMessage, invalidPublicKey, invalidSignature)
	for _, mode := range []string{
		"success", "allocation_failure", "public_key_size", "private_key_size",
		"signature_large", "signature_small", "sign_failure", "signature_length",
		"verify_failure", "keypair_failure",
	} {
		t.Run(mode, func(t *testing.T) {
			originalTrace := filepath.Join(t.TempDir(), "original.trace")
			serverTrace := filepath.Join(t.TempDir(), "server.trace")
			environment := "MESH_OQS_MODE=" + mode
			expected := runCryptoBaseline(t, baseline, inputs, environment, "MESH_OQS_TRACE="+originalTrace)
			actual := runCryptoProcess(t, provider, inputs, environment, "MESH_OQS_TRACE="+serverTrace)
			if !reflect.DeepEqual(actual, expected) {
				t.Fatal("C library failure changed result bytes, nil values or error identity")
			}
			original, err := os.ReadFile(originalTrace)
			if err != nil {
				t.Fatal(err)
			}
			generated, err := os.ReadFile(serverTrace)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(original, generated) {
				t.Fatalf("native allocation, calls or cleanup changed:\noriginal: %s\nGo: %s", original, generated)
			}
		})
	}
}
