package server

import (
	"context"
	"io"
	"os"
	"testing"

	"mesh/internal/authn"
	"mesh/internal/netutil"
	"mesh/internal/settings"
)

func meshCompatibilityTestMeshEnvironmentPreservesInstalledConfiguration(test *testing.T) {
	test.Setenv("DAOCHI_DB", "/var/lib/daochi/daochi.db")
	test.Setenv("DAOCHI_NODE_IDENTITY_KEY_FILE", "/etc/daochi/node.key")
	test.Setenv("MESH_DB", "")
	test.Setenv("MESH_NODE_IDENTITY_KEY_FILE", "")

	if os.Unsetenv("MESH_DB") != nil ||

		(os.Unsetenv("MESH_NODE_IDENTITY_KEY_FILE") != nil) {
		test.Fatal("could not unset the Mesh environment")
	}
	db := settings.EnvString("MESH_DB", "missing")
	key := settings.EnvString("MESH_NODE_IDENTITY_KEY_FILE", "missing")
	if db != "/var/lib/daochi/daochi.db" || key != "/etc/daochi/node.key" {

		arguments := [2]any{db, key}

		test.Fatalf("installed paths changed: database %q, key %q", arguments[:2:2]...)
	}
	test.Setenv("MESH_DB", "/existing/selected.db")
	if settings.EnvString("MESH_DB", "missing") != "/existing/selected.db" {
		test.Fatal("Mesh config did not prefer the database selected by the owner")
	}
	test.Setenv("MESH_DB", "")
	if settings.EnvString("MESH_DB", "fallback") != "fallback" {
		test.Fatal("explicit empty Mesh value must not load legacy state")
	}
}

func TestMeshEnvironmentPreservesInstalledConfiguration(t *testing.T) {
	meshCompatibilityTestMeshEnvironmentPreservesInstalledConfiguration(t)
}

func meshCompatibilityTestMeshAndDaochiHeadersShareSignatureBytes(test *testing.T) {
	user := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

	userHeaders := [2]string{"X-Mesh-User", "X-Daochi-User"}

	signatureHeaders := [2]string{"X-Mesh-Signature", "X-Daochi-Signature"}

	for index := int64(0); index <= 1; index++ {
		var body io.Reader
		request := netutil.HTTPNewRequest(context.Background(), "POST", "/api/v1/sync/login", body)
		if request.Error != nil {

			arguments := [1]any{request.Error}

			test.Fatalf("build request: %v", arguments[:1:1]...)
		}
		header := request.Value.Header
		header.Set(userHeaders[index], user)
		header.Set(signatureHeaders[index], "proof")
		account := authn.UserHeader(request.Value)
		signature := syncRequestSignatureHeader(request.Value)
		if account.Value != user || signature.Value != "proof" || signature.Context != "mesh-sync-v1" {

			arguments := [3]any{userHeaders[index], account, signature}

			test.Fatalf("%s changed signed headers: %+v, %+v", arguments[:3:3]...)
		}
	}
}

func TestMeshAndDaochiHeadersShareSignatureBytes(t *testing.T) {
	meshCompatibilityTestMeshAndDaochiHeadersShareSignatureBytes(t)
}
