package server

import (
	"crypto/ed25519"
	"encoding/json"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"mesh/internal/signing"
	"mesh/internal/wire"
)

type TelegramInitIdentity struct {
	BotID      int64
	UserID     int64
	AuthDate   int64
	Digest     string
	StartParam string
	ChatType   string
	Valid      bool
}

type Unescaped struct {
	Value string
	Error error
}

type Integer struct {
	Value int64
	Error error
}

type InitUser struct {
	ID    int64 `json:"id"`
	IsBot bool  `json:"is_bot"`
}

func telegramInitUnescape(value string) Unescaped {
	var result Unescaped
	result.Value, result.Error = url.QueryUnescape(value)
	return result
}

func telegramInitParseInteger(value string, base int, bits int) Integer {
	var result Integer
	result.Value, result.Error = strconv.ParseInt(value, base, bits)
	return result
}

func telegramInitLaunchToken(value string) string {
	if len(value) > 512 {
		return ""
	}
	for index := int64(0); index < int64(len(value)); index++ {
		octet := value[index]
		if (octet < 48 || octet > 57) && (octet < 65 || octet > 90) && (octet < 97 || octet > 122) && octet != 45 && octet != 95 {
			return ""
		}
	}
	return value
}

func telegramInitBotID(token string) int64 {
	parts := strings.Split(token, ":")
	if len(parts) != 2 || int64(len(parts[1])) < 1 {
		return 0
	}
	parsed := telegramInitParseInteger(parts[0], 10, 64)
	if parsed.Error != nil || parsed.Value <= 0 || (strconv.FormatInt(int64(parsed.Value), 10) !=
		parts[0]) {
		return 0
	}
	return parsed.Value
}

func telegramInitValidateWithKey(raw string, token string, now int64, productionKey string) TelegramInitIdentity {
	var result TelegramInitIdentity
	result.BotID = telegramInitBotID(token)
	if len(raw) < 1 || len(raw) > 16384 || result.BotID == 0 {
		return result
	}
	var fields map[string]string
	var seen map[string]bool
	var names []string
	for _, pair := range strings.Split(raw, "&") {
		parts := strings.Split(pair, "=")
		if len(parts) != 2 {
			return result
		}
		name := telegramInitUnescape(parts[0])
		value := telegramInitUnescape(parts[1])
		if name.Error != nil || value.Error != nil || len(name.Value) == 0 || strings.ContainsAny(name.Value, "\n\r\x00=") || strings.ContainsAny(value.Value, "\n\r\x00") || seen[name.Value] {
			return result
		}
		if seen == nil {
			seen = make(map[string]bool)
		}
		seen[name.Value] = true
		if fields == nil {
			fields = make(map[string]string)
		}
		fields[name.Value] = value.Value
		names = append(names, name.Value)
	}
	if !authorizationHexID(fields["hash"],
		64) || (fields["auth_date"] ==
		"") || (fields["user"] ==
		"") {
		return result
	}
	sort.Strings(names)
	var hmacFields []string
	var signatureFields []string
	for _, name := range names {
		if name != "hash" {
			parts := []string{name, "=", fields[name]}
			line := strings.Join(parts, "")
			hmacFields = append(hmacFields, line)
			if name != "signature" {
				signatureFields = append(signatureFields, line)
			}
		}
	}
	secret := signing.HMACSHA256([]byte("WebAppData"), token)
	digest := signing.HMACSHA256([]byte(secret.Value), strings.Join(hmacFields, "\n"))
	received := wire.DecodeBinaryField(fields["hash"])
	if secret.Error != "" || digest.Error != "" || received.Error != "" || !signing.EqualText(digest.Value, received.Value) {
		return result
	}
	if seen["signature"] {
		key := wire.DecodeBinaryField(productionKey)
		signature := wire.DecodeBase64(fields["signature"],
			true, false)
		if signature.Error != "" {
			signature = wire.DecodeBase64(fields["signature"],
				true, true)
		}
		parts := []string{strconv.FormatInt(int64(result.BotID), 10), ":WebAppData\n", strings.Join(signatureFields, "\n"), ""}
		if key.Error != "" || len(key.Value) != 32 || signature.Error != "" || len(signature.Value) != 64 || !ed25519.Verify(ed25519.PublicKey([]byte(key.Value)), []byte(strings.Join(parts, "")), []byte(signature.Value)) {
			return result
		}
	}
	parsed := telegramInitParseInteger(fields["auth_date"],
		10, 64)
	invalidDate := parsed.Error != nil
	if !invalidDate {
		authDate := fields["auth_date"]
		invalidDate = strconv.FormatInt(int64(parsed.Value), 10) != authDate
	}
	if invalidDate || parsed.Value <= now-300 || parsed.Value > now || !wire.ValidStrictJSON(fields["user"]) {
		return result
	}
	var user InitUser
	if json.Unmarshal([]byte(fields["user"]), &user) != nil || user.ID <= 0 || user.ID > 4503599627370495 || user.IsBot {
		return result
	}
	result.AuthDate = parsed.Value
	result.UserID = user.ID
	result.StartParam = telegramInitLaunchToken(fields["start_param"])
	chat := fields["chat_type"]
	if chat == "sender" || chat == "private" || chat == "group" || chat == "supergroup" || chat == "channel" {
		result.ChatType = chat
	}
	replay := []string{strconv.FormatInt(int64(result.BotID), 10), "\n", strings.Join(hmacFields, "\n")}
	result.Digest = signing.SHA256Hex([]byte(strings.Join(replay, "")))
	result.Valid = true
	return result
}

func telegramInitValidate(raw string, token string, now int64) TelegramInitIdentity {
	return telegramInitValidateWithKey(raw, token, now, "e7bf03a2fa4602af4580703d88dda5bb59f32ed8b02a56c187fe7d34caed242d")
}
