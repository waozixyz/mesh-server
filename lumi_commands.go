package main

import (
	_ "embed"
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

func lumiCommandsParse(input string) ParsedCommand {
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
		diary_command := command[:colon]
		diary_address := strings.IndexAny(diary_command, "@")
		if diary_address >= 0 {
			diary_command = diary_command[:diary_address]
		}
		if strings.EqualFold(diary_command, "journal") || strings.EqualFold(diary_command, "diary") {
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
	jsonUnmarshal(lumiCommandData, &result)
	return result
}

func lumiCommandsKnown(command string) bool {
	{
		loop_items_0 := lumiCommandsCatalogue()
		loop_view_0 := loop_items_0[:len(loop_items_0):len(loop_items_0)]
		loop_count_0 := int64(len(loop_view_0))
		var loop_cursor_0 int64 = 0
		for loop_cursor_0 < loop_count_0 {
			loop_index_0 := loop_cursor_0
			item := loop_view_0[loop_index_0]
			if item.Command == command {
				return true
			}
			loop_cursor_0++
		}
	}
	return command == "suggest" || command == "theme" || command == "appearance" || command == "settings" || command == "light" || command == "dark" || command == "system"
}

func lumiCommandsUsage(command string) string {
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

func lumiCommandsHelp(linked bool) string {
	value_0 := ""
	if linked {
		value_0 = "Lumi answers while Inner Breeze is open on one of your devices. Write normally or use a command:\n\n"
	} else {
		value_0 = "Open Inner Breeze, sign in, then open Profile, Telegram input, and tap Connect Telegram to link this chat.\n\n"
	}
	introduction := value_0
	output := introduction
	{
		loop_items_2 := lumiCommandsCatalogue()
		loop_view_2 := loop_items_2[:len(loop_items_2):len(loop_items_2)]
		loop_count_2 := int64(len(loop_view_2))
		var loop_cursor_2 int64 = 0
		for loop_cursor_2 < loop_count_2 {
			loop_index_2 := loop_cursor_2
			item := loop_view_2[loop_index_2]
			parts := []string{output, "/", item.Command, " — ", item.Description, "\n"}
			output = strings.Join(parts, "")
			loop_cursor_2++
		}
	}
	examples := []string{output, "\nExamples:\n/todo Buy tea\n/done Buy tea\n/habit Drink water\n/journal A calm morning\n/progress meditation 7\n/feedback Describe a problem (asks before sending)"}
	return strings.Join(examples, "")
}
