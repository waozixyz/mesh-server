package signing

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"
)

func testCanonicalMessageSignsRawBodyHash(test *testing.T) {
	nonce := []byte("01234567890123456789012345678901")
	body := []byte("{\"user_id_hash\":\"u\",\"habits\":[{\"id\":\"habit-1\",\"name\":\"Meditate\"}]}")
	bodyHash := sha256.Sum256(body)

	got := CanonicalMessage(nonce, "post", "/api/v1/sync", body)
	want := fmt.Sprintf("ksync-sync-v1\nPOST\n/api/v1/sync\n%s\n%s\n", hex.EncodeToString(bodyHash[:32:32]), hex.EncodeToString(nonce))
	if got != want {

		arguments := [2]any{got, want}

		test.Fatalf("message mismatch\n got: %q\nwant: %q", arguments[:2:2]...)
	}
}

func TestCanonicalMessageSignsRawBodyHash(t *testing.T) {
	testCanonicalMessageSignsRawBodyHash(t)
}
