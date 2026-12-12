package main

import (
	"strings"
)

type Keyboard struct {
	InlineKeyboard [3][1]TelegramButton `json:"inline_keyboard"`
}

func telegramAccountMenuUser(Value *URL) *UrlUserinfo {
	return Value.User
}

func telegramAccountMenuRawQuery(Value *URL) string {
	return Value.RawQuery
}

func telegramAccountMenuFragment(Value *URL) string {
	return Value.Fragment
}

func telegramAccountMenuOpaque(Value *URL) string {
	return Value.Opaque
}

func telegramAccountMenuEntryHostValid(target *URL) bool {
	authority := urlHost(target)
	hostname := target.Hostname()
	if len(authority) == 0 || len(hostname) == 0 || authority[(int64(len(authority))-1)] == 58 {
		return false
	}
	port := target.Port()
	if len(port) > 0 {
		if len(port) > 5 {
			return false
		}
		var number int32 = 0
		for it_index := int64(0); it_index < int64(len(port)); it_index++ {
			octet := port[it_index]
			if octet < 48 || octet > 57 {
				return false
			}
			number = (number * 10) + int32((octet - 48))
		}
		if number < 1 || number > 65535 {
			return false
		}
	}
	if authority[0] == 91 {
		return strings.ContainsAny(hostname, ":") && netValidIP(netParseIP(hostname))
	}
	if len(hostname) > 253 {
		return false
	}
	var labelLength int32 = 0
	var previous uint8 = 0
	for it_index := int64(0); it_index < int64(len(hostname)); it_index++ {
		octet := hostname[it_index]
		if octet == 46 {
			if labelLength == 0 || previous == 45 {
				return false
			}
			labelLength = 0
		} else {
			if (octet < 48 || octet > 57) && (octet < 65 || octet > 90) && (octet < 97 || octet > 122) && octet != 45 {
				return false
			}
			if (labelLength == 0 && octet == 45) || labelLength >= 63 {
				return false
			}
			labelLength++
		}
		previous = octet
	}
	return previous != 45
}

func telegramAccountMenuEntryURLValid(value string) bool {
	if len(value) < 1 || len(value) > 2048 || !strings.HasPrefix(value, "https://") || strings.ContainsAny(value, "%\\# \t\r\n") {
		return false
	}
	for it_index := int64(0); it_index < int64(len(value)); it_index++ {
		octet := value[it_index]
		if octet < 33 || octet > 126 {
			return false
		}
	}
	parsed := urlParse(value)
	if parsed.Error != nil || parsed.Value == nil {
		return false
	}
	target := parsed.Value
	if urlScheme(target) != "https" || !telegramAccountMenuEntryHostValid(target) || (telegramAccountMenuUser(target) !=
		nil) || telegramAccountMenuFragment(target) != "" || telegramAccountMenuOpaque(target) != "" {
		return false
	}
	query := telegramAccountMenuRawQuery(target)
	if len(query) != 34 || !strings.HasPrefix(query, "r=") {
		return false
	}
	for index := int64(2); index <= 33; index++ {
		octet := query[index]
		if (octet < 48 || octet > 57) && (octet < 97 || octet > 102) {
			return false
		}
	}
	return true
}

func telegramAccountMenuBuild(createURL string, restoreURL string, connectURL string) KeyboardJSON {
	if !telegramAccountMenuEntryURLValid(createURL) || !telegramAccountMenuEntryURLValid(restoreURL) || !telegramAccountMenuEntryURLValid(connectURL) {
		return KeyboardJSON([]byte(""))
	}
	urls := [3]string{createURL, restoreURL, connectURL}
	labels := [3]string{"Create account", "Restore account", "Connect existing account"}
	var web [3]WebApp
	var keyboard Keyboard
	for index := int64(0); index <= 2; index++ {
		(web[index]).Url = urls[index]
		keyboard.InlineKeyboard[index][0] = TelegramButton{Text: labels[index], WebApp: &(web[index])}
	}
	encoded := jsonMarshal(keyboard)
	if encoded.Error != nil {
		return KeyboardJSON([]byte(""))
	}
	return KeyboardJSON(encoded.Value)
}

func telegramAccountMenuSend(token string, sender int64, createURL string, restoreURL string, connectURL string) bool {
	if token == "" || sender <= 0 {
		return false
	}
	keyboard := telegramAccountMenuBuild(createURL, restoreURL, connectURL)
	if len(keyboard) == 0 {
		return false
	}
	explanation := [4]string{"Create or restore your account on your device. Your private owner key stays there. ", "Connect an existing account by approving access in Inbe. ", "Never send private keys or recovery passphrases in this chat. ", "App actions need an active Inbe session and are handled by Inbe."}
	var value_1 TelegramSend
	value_1.ChatId = sender
	value_1.Text = strings.Join(explanation[:4:4], "")
	value_1.ReplyMarkup = keyboard
	message := value_1
	return telegramTransportCall(token, "sendMessage", message)
}
