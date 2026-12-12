package main

import (
	"os"
	"testing"
)

func meshCompatibilityTestMeshEnvironmentPreservesInstalledConfiguration(test *Test) {
	testingTestSetenv(test, "DAOCHI_DB", "/var/lib/daochi/daochi.db")
	testingTestSetenv(test, "DAOCHI_NODE_IDENTITY_KEY_FILE", "/etc/daochi/node.key")
	testingTestSetenv(test, "MESH_DB", "")
	testingTestSetenv(test, "MESH_NODE_IDENTITY_KEY_FILE", "")

	if os.Unsetenv("MESH_DB") !=
		nil ||

		(os.Unsetenv("MESH_NODE_IDENTITY_KEY_FILE") !=
			nil) {
		testingTestFatal(test, "could not unset the Mesh environment")
	}
	db := configEnvString("MESH_DB", "missing")
	key := configEnvString("MESH_NODE_IDENTITY_KEY_FILE", "missing")
	if db != "/var/lib/daochi/daochi.db" || key != "/etc/daochi/node.key" {

		arguments := [2]any{db, key}

		testingTestFatalf(test, "installed paths changed: database %q, key %q", arguments[:2:2])
	}
	testingTestSetenv(test, "MESH_DB", "/existing/selected.db")
	if configEnvString("MESH_DB", "missing") != "/existing/selected.db" {
		testingTestFatal(test, "Mesh config did not prefer the database selected by the owner")
	}
	testingTestSetenv(test, "MESH_DB", "")
	if configEnvString("MESH_DB", "fallback") != "fallback" {
		testingTestFatal(test, "explicit empty Mesh value must not load legacy state")
	}
}

func TestMeshEnvironmentPreservesInstalledConfiguration(export_arg_0 *testing.T) {
	meshCompatibilityTestMeshEnvironmentPreservesInstalledConfiguration(export_arg_0)
}

func meshCompatibilityTestMeshAndDaochiHeadersShareSignatureBytes(test *Test) {
	user := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

	user_headers := [2]string{"X-Mesh-User", "X-Daochi-User"}

	signature_headers := [2]string{"X-Mesh-Signature", "X-Daochi-Signature"}

	for index := int64(0); index <= 1; index++ {
		var body Reader
		request := httpNewRequest(contextBackground(), "POST", "/api/v1/sync/login", body)
		if request.Error != nil {

			arguments := [1]any{request.Error}

			testingTestFatalf(test, "build request: %v", arguments[:1:1])
		}
		header := httpHeaders(request.Value)
		httpSetHeader(header, user_headers[index], user)
		httpSetHeader(header, signature_headers[index], "proof")
		account := httpAuthUserHeader(request.Value)
		signature := syncRequestSignatureHeader(request.Value)
		if account.Value != user || signature.Value != "proof" || signature.Context != "mesh-sync-v1" {

			arguments := [3]any{user_headers[index], account, signature}

			testingTestFatalf(test, "%s changed signed headers: %+v, %+v", arguments[:3:3])
		}
	}
}

func TestMeshAndDaochiHeadersShareSignatureBytes(export_arg_0 *testing.T) {
	meshCompatibilityTestMeshAndDaochiHeadersShareSignatureBytes(export_arg_0)
}
