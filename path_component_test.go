package main

import "testing"

func pathComponentTestRejectsNavigationAndAliases(test *Test) {

	invalid := [8]string{"", ".", "..", "../other", "a/../b", "/absolute", "a\\b", "app\x00"}

	for _, name := range invalid {
		result := pathComponentValidate(name)

		if result.Error == nil {

			arguments := [1]any{name}

			testingTestFatalf(test, "unsafe path component accepted: %q", arguments[:1:1])
		}
	}

	valid := [4]string{"shovey.classic", "app_name", "0123456789abcdef", "release-v2.json"}

	for _, name := range valid {
		result := pathComponentValidate(name)

		if result.Error != nil || result.Value != name {

			arguments := [3]any{name, result.Value, result.Error}

			testingTestFatalf(test, "valid component changed: %q became %q (%v)", arguments[:3:3])
		}
	}
}

func TestPathComponentRejectsNavigationAndAliases(export_arg_0 *testing.T) {
	pathComponentTestRejectsNavigationAndAliases(export_arg_0)
}

func pathComponentTestNamespacesRejectFilesystemNavigation(test *Test) {

	invalid := [7]string{".", "..", "../app", "app/..", "app\\..", "/app", "app\x00"}

	for _, value := range invalid {
		if identityValidNamespace(value) {

			arguments := [1]any{value}

			testingTestFatalf(test, "filesystem navigation accepted as namespace: %q", arguments[:1:1])
		}
	}

	valid := [5]string{"app", "shovey.classic", "org.example.app", "app-1", "app_name"}

	for _, value := range valid {

		if !identityValidNamespace(value) {

			arguments := [1]any{value}

			testingTestFatalf(test, "valid application namespace rejected: %q", arguments[:1:1])
		}
	}
}

func TestNamespacesRejectFilesystemNavigation(export_arg_0 *testing.T) {
	pathComponentTestNamespacesRejectFilesystemNavigation(export_arg_0)
}
