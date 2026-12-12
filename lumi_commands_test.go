package main

import "testing"

func lumiCommandsTestLumiCommandAddressAndArguments(test *Test) {

	addressed := [2]string{"/journal@inlumi_bot  A calm morning\n水を飲む  ", "/JOURNAL@INLUMI_BOT  A calm morning\n水を飲む  "}

	for _, input := range addressed {
		got := lumiCommandsParse(input)

		if got.Foreign || got.Name != "journal" || got.Message != "/journal  A calm morning\n水を飲む  " ||
			!got.HasArgument {

			arguments := [1]any{got}

			testingTestFatalf(test, "command changed its arguments: %#v", arguments[:1:1])
		}
	}

	foreign := [3]string{"/todo@other_bot text", "/todo@inlumi_bot.evil text", "/todo@ text"}

	for _, input := range foreign {

		if !lumiCommandsParse(input).
			Foreign {

			arguments := [1]any{input}

			testingTestFatalf(test, "accepted foreign bot command %q", arguments[:1:1])
		}
	}

	if lumiCommandsParse("/todo \t\n").
		HasArgument {
		testingTestFatal(test, "whitespace counted as a task title")
	}
	message := "hello @inlumi_bot\n/journal private text"
	plain := lumiCommandsParse(message)
	if plain.Name != "" || plain.Message != message {
		testingTestFatal(test, "ordinary chat was interpreted as a command")
	}

	diary := [2]string{"/journal: A calm morning", "/diary: A calm morning"}

	for _, input := range diary {
		got := lumiCommandsParse(input)

		if !lumiCommandsKnown(got.Name) ||
			got.Message != input {
			testingTestFatal(test, "existing diary colon syntax was rejected or changed")
		}
	}
	colon := lumiCommandsParse("/journal@inlumi_bot: A calm morning")
	if colon.Foreign || colon.Name != "journal" || colon.Message != "/journal: A calm morning" {
		testingTestFatal(test, "addressed diary colon syntax did not preserve content")
	}

	if !lumiCommandsParse("/diary@other_bot: Private text").
		Foreign {
		testingTestFatal(test, "addressed diary colon syntax accepted another bot")
	}
}

func TestLumiCommandAddressAndArguments(export_arg_0 *testing.T) {
	lumiCommandsTestLumiCommandAddressAndArguments(export_arg_0)
}
