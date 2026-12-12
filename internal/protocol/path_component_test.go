package protocol

import (
	"testing"

	"mesh/internal/wire"
)

func pathComponentTestRejectsNavigationAndAliases(test *testing.T) {

	invalid := [8]string{"", ".", "..", "../other", "a/../b", "/absolute", "a\\b", "app\x00"}

	for _, name := range invalid {
		result := PathComponentValidate(name)

		if result.Error == nil {

			arguments := [1]any{name}

			test.Fatalf("unsafe path component accepted: %q", arguments[:1:1]...)
		}
	}

	valid := [4]string{"shovey.classic", "app_name", "0123456789abcdef", "release-v2.json"}

	for _, name := range valid {
		result := PathComponentValidate(name)

		if result.Error != nil || result.Value != name {

			arguments := [3]any{name, result.Value, result.Error}

			test.Fatalf("valid component changed: %q became %q (%v)", arguments[:3:3]...)
		}
	}
}

func TestPathComponentRejectsNavigationAndAliases(t *testing.T) {
	pathComponentTestRejectsNavigationAndAliases(t)
}

func pathComponentTestNamespacesRejectFilesystemNavigation(test *testing.T) {

	invalid := [7]string{".", "..", "../app", "app/..", "app\\..", "/app", "app\x00"}

	for _, value := range invalid {
		if wire.ValidNamespace(value) {

			arguments := [1]any{value}

			test.Fatalf("filesystem navigation accepted as namespace: %q", arguments[:1:1]...)
		}
	}

	valid := [5]string{"app", "shovey.classic", "org.example.app", "app-1", "app_name"}

	for _, value := range valid {

		if !wire.ValidNamespace(value) {

			arguments := [1]any{value}

			test.Fatalf("valid application namespace rejected: %q", arguments[:1:1]...)
		}
	}
}

func TestNamespacesRejectFilesystemNavigation(t *testing.T) {
	pathComponentTestNamespacesRejectFilesystemNavigation(t)
}
