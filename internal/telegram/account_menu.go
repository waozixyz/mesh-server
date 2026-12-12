package telegram

import (
	"encoding/json"
	"net"
	"net/url"
	"strings"

	"mesh/internal/netutil"
	"mesh/internal/wire"
)

type Keyboard struct {
	InlineKeyboard [3][1]TelegramButton `json:"inline_keyboard"`
}

func menuEntryHostValid(target *url.URL) bool {
	authority := target.Host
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
		for offsetIndex := int64(0); offsetIndex < int64(len(port)); offsetIndex++ {
			octet := port[offsetIndex]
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
		return strings.ContainsAny(hostname, ":") && netutil.ValidIP(net.ParseIP(hostname))
	}
	if len(hostname) > 253 {
		return false
	}
	var labelLength int32 = 0
	var previous uint8 = 0
	for offsetIndex := int64(0); offsetIndex < int64(len(hostname)); offsetIndex++ {
		octet := hostname[offsetIndex]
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

func menuEntryURLValid(value string) bool {
	if len(value) < 1 || len(value) > 2048 || !strings.HasPrefix(value, "https://") || strings.ContainsAny(value, "%\\# \t\r\n") {
		return false
	}
	for offsetIndex := int64(0); offsetIndex < int64(len(value)); offsetIndex++ {
		octet := value[offsetIndex]
		if octet < 33 || octet > 126 {
			return false
		}
	}
	parsed := netutil.UrlParse(value)
	if parsed.Error != nil || parsed.Value == nil {
		return false
	}
	target := parsed.Value
	if target.Scheme != "https" || !menuEntryHostValid(target) || (target.User != nil) || target.Fragment != "" || target.Opaque != "" {
		return false
	}
	query := target.RawQuery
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

func menuBuild(createURL string, restoreURL string, connectURL string) json.RawMessage {
	if !menuEntryURLValid(createURL) || !menuEntryURLValid(restoreURL) || !menuEntryURLValid(connectURL) {
		return json.RawMessage([]byte(""))
	}
	urls := [3]string{createURL, restoreURL, connectURL}
	labels := [3]string{"Create account", "Restore account", "Connect existing account"}
	var web [3]WebApp
	var keyboard Keyboard
	for index := int64(0); index <= 2; index++ {
		(web[index]).Url = urls[index]
		keyboard.InlineKeyboard[index][0] = TelegramButton{Text: labels[index], WebApp: &(web[index])}
	}
	encoded := wire.MarshalJSON(keyboard)
	if encoded.Error != nil {
		return json.RawMessage([]byte(""))
	}
	return json.RawMessage(encoded.Value)
}

func MenuSend(token string, sender int64, createURL string, restoreURL string, connectURL string) bool {
	if token == "" || sender <= 0 {
		return false
	}
	keyboard := menuBuild(createURL, restoreURL, connectURL)
	if len(keyboard) == 0 {
		return false
	}
	explanation := [4]string{"Create or restore your account on your device. Your private owner key stays there. ", "Connect an existing account by approving access in Inbe. ", "Never send private keys or recovery passphrases in this chat. ", "App actions need an active Inbe session and are handled by Inbe."}
	var message TelegramSend
	message.ChatId = sender
	message.Text = strings.Join(explanation[:4:4], "")
	message.ReplyMarkup = keyboard
	return call(token, "sendMessage", message)
}
