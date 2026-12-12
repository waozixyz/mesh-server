package main

import (
	fmt "fmt"
	testing "testing"
)

type Test = testing.T

type Fuzzer = testing.F

type TestCase func(*Test)

type StringFuzzCase func(*Test, string)

func testingTestRenderRaw(Pattern string, Arguments []any) string {
	return fmt.Sprintf(Pattern, Arguments...)
}

func testingTestFatal(test *Test, message string) {
	(*testing.T).Helper(test)
	(*testing.T).Fatal(test, message)
}

func testingTestFatalf(test *Test, format string, arguments []any) {
	(*testing.T).Helper(test)
	message := testingTestRenderRaw(format, arguments)
	(*testing.T).Fatal(test, message)
}

func testingTestRun(test *Test, name string, callback TestCase) bool {
	(*testing.T).Helper(test)
	return (*testing.T).Run(test, name, callback)
}

func testingTestSetenv(test *Test, key string, value string) {
	(*testing.T).Helper(test)
	(*testing.T).Setenv(test, key, value)
}

func testingTestTempDir(test *Test) string {
	(*testing.T).Helper(test)
	return (*testing.T).TempDir(test)
}

func testingTestAddString(test *Fuzzer, value string) {
	(*testing.F).Add(test, value)
}

func testingTestFuzzString(test *Fuzzer, callback StringFuzzCase) {
	(*testing.F).Fuzz(test, callback)
}
