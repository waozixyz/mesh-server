package telegram

import "testing"

func lumiCommandsTestLumiCommandAddressAndArguments(test *testing.T) {

	addressed := [2]string{"/journal@inlumi_bot  A calm morning\n水を飲む  ", "/JOURNAL@INLUMI_BOT  A calm morning\n水を飲む  "}

	for _, input := range addressed {
		got := LumiCommandsParse(input)

		if got.Foreign || got.Name != "journal" || got.Message != "/journal  A calm morning\n水を飲む  " ||
			!got.HasArgument {

			arguments := [1]any{got}

			test.Fatalf("command changed its arguments: %#v", arguments[:1:1]...)
		}
	}

	foreign := [3]string{"/todo@other_bot text", "/todo@inlumi_bot.evil text", "/todo@ text"}

	for _, input := range foreign {

		if !LumiCommandsParse(input).Foreign {

			arguments := [1]any{input}

			test.Fatalf("accepted foreign bot command %q", arguments[:1:1]...)
		}
	}

	if LumiCommandsParse("/todo \t\n").HasArgument {
		test.Fatal("whitespace counted as a task title")
	}
	message := "hello @inlumi_bot\n/journal private text"
	plain := LumiCommandsParse(message)
	if plain.Name != "" || plain.Message != message {
		test.Fatal("ordinary chat was interpreted as a command")
	}

	diary := [2]string{"/journal: A calm morning", "/diary: A calm morning"}

	for _, input := range diary {
		got := LumiCommandsParse(input)

		if !LumiCommandsKnown(got.Name) ||
			got.Message != input {
			test.Fatal("existing diary colon syntax was rejected or changed")
		}
	}
	colon := LumiCommandsParse("/journal@inlumi_bot: A calm morning")
	if colon.Foreign || colon.Name != "journal" || colon.Message != "/journal: A calm morning" {
		test.Fatal("addressed diary colon syntax did not preserve content")
	}

	if !LumiCommandsParse("/diary@other_bot: Private text").Foreign {
		test.Fatal("addressed diary colon syntax accepted another bot")
	}
}

func TestLumiCommandAddressAndArguments(t *testing.T) {
	lumiCommandsTestLumiCommandAddressAndArguments(t)
}
