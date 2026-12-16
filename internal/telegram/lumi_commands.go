package telegram

import (
	_ "embed"
	"encoding/json"
	"strings"
)

//go:embed lumi_commands.json
var lumiCommandData []byte

type BotCommand struct {
	Command     string `json:"command"`
	Description string `json:"description"`
}

type ParsedCommand struct {
	Name        string
	Message     string
	Foreign     bool
	HasArgument bool
}

func LumiCommandsParse(input string) ParsedCommand {
	result := ParsedCommand{Message: input}
	if len(input) == 0 || input[0] != 47 {
		return result
	}
	boundary := strings.IndexAny(input, " \t\r\n")
	if boundary < 0 {
		boundary = len(input)
	}
	command := input[1:boundary]
	colon := strings.IndexAny(command, ":")
	if colon >= 0 {
		diaryCommand := command[:colon]
		diaryAddress := strings.IndexAny(diaryCommand, "@")
		if diaryAddress >= 0 {
			diaryCommand = diaryCommand[:diaryAddress]
		}
		if strings.EqualFold(diaryCommand, "journal") || strings.EqualFold(diaryCommand, "diary") {
			boundary = colon + 1
			command = input[1:boundary]
		}
	}
	address := strings.IndexAny(command, "@")
	if address >= 0 {
		if !strings.EqualFold(command[(address+1):], "inlumi_bot") {
			result.Foreign = true
			return result
		}
		command = command[:address]
	}
	result.Name = strings.ToLower(command)
	result.HasArgument = strings.TrimSpace(input[boundary:]) != ""
	parts := []string{"/", result.Name, input[boundary:]}
	result.Message = strings.Join(parts, "")
	return result
}

func lumiCommandsCatalogue() []BotCommand {
	var result []BotCommand
	_ = json.Unmarshal(lumiCommandData, &result)
	return result
}

func LumiCommandsKnown(command string) bool {
	for _, item := range lumiCommandsCatalogue() {
		if item.Command == command {
			return true
		}
	}
	return command == "suggest" || command == "theme" || command == "appearance" || command == "settings" || command == "light" || command == "dark" || command == "system"
}

func LumiCommandsUsage(command string) string {
	if command == "todo" {
		return "/todo <task title>"
	}
	if command == "done" {
		return "/done <task title>"
	}
	if command == "reopen" {
		return "/reopen <task title>"
	}
	if command == "feedback" {
		return "/feedback <problem or suggestion>"
	}
	if command == "suggest" {
		return "/suggest <suggestion>"
	}
	if command == "theme" {
		return "/theme <theme name>"
	}
	return ""
}

func LumiCommandsHelp(linked bool) string {
	introduction := ""
	if linked {
		introduction = "Lumi answers while Inner Breeze is open on one of your devices. Write normally or use a command:\n\n"
	} else {
		introduction = "Open Inner Breeze, sign in, then open Profile, Telegram input, and tap Connect Telegram to link this chat.\n\n"
	}
	output := introduction + "Breeze feedback/support works without the app open. /support explains what is shared with the maintainer before you start; /end stops sharing. Ordinary private Lumi chat is separate.\n\n"
	for _, item := range lumiCommandsCatalogue() {
		parts := []string{output, "/", item.Command, " — ", item.Description, "\n"}
		output = strings.Join(parts, "")
	}
	examples := []string{output, "\nExamples:\n/todo Buy tea\n/done Buy tea\n/habit Drink water\n/journal A calm morning\n/progress meditation 7\n/feedback Describe a problem (asks before sending)"}
	return strings.Join(examples, "")
}
