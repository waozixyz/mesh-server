package main

import (
	"net/url"
	"sort"
	"strconv"
	"strings"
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
	Error Error
}

type Integer struct {
	Value int64
	Error Error
}

type InitUser struct {
	ID    int64 `json:"id"`
	IsBot bool  `json:"is_bot"`
}

func telegramInitUnescape(Value string) Unescaped {
	var result Unescaped
	result.Value, result.Error = url.QueryUnescape(Value)
	return result
}

func telegramInitParseInteger(Value string, Base int, Bits int) Integer {
	var result Integer
	result.Value, result.Error = strconv.ParseInt(Value, Base, Bits)
	return result
}

func telegramInitLaunchToken(value string) string {
	if len(value) > 512 {
		return ""
	}
	for it_index := int64(0); it_index < int64(len(value)); it_index++ {
		octet := value[it_index]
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
	{
		loop_items_8 := strings.Split(raw, "&")
		loop_view_8 := loop_items_8[:len(loop_items_8):len(loop_items_8)]
		loop_count_8 := int64(len(loop_view_8))
		var loop_cursor_8 int64 = 0
		for loop_cursor_8 < loop_count_8 {
			loop_index_8 := loop_cursor_8
			pair := loop_view_8[loop_index_8]
			parts := strings.Split(pair, "=")
			if len(parts) != 2 {
				return result
			}
			name := telegramInitUnescape(parts[0])
			value := telegramInitUnescape(parts[1])
			if name.Error != nil || value.Error != nil || len(name.Value) == 0 || strings.ContainsAny(name.Value, "\n\r\x00=") || strings.ContainsAny(value.Value, "\n\r\x00") || seen[name.Value] {
				return result
			}
			value_13 := &seen
			value_14 := name.Value
			value_15 := true
			if (*value_13) == nil {
				(*value_13) = make(map[string]bool)
			}
			(*value_13)[value_14] = value_15
			value_16 := &fields
			value_17 := name.Value
			value_18 := value.Value
			if (*value_16) == nil {
				(*value_16) = make(map[string]string)
			}
			(*value_16)[value_17] = value_18
			names = append(names, name.Value)
			loop_cursor_8++
		}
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
	secret := hmacSha256HMACSHA256([]byte("WebAppData"), token)
	digest := hmacSha256HMACSHA256([]byte(secret.Value), strings.Join(hmacFields, "\n"))
	received := codecDecodeBinaryField(fields["hash"])
	if secret.Error != "" || digest.Error != "" || received.Error != "" || !constantTimeConstantTimeTextEqual(digest.Value, received.Value) {
		return result
	}
	if seen["signature"] {
		key := codecDecodeBinaryField(productionKey)
		signature := codecDecodeBase64(fields["signature"],
			true, false)
		if signature.Error != "" {
			signature = codecDecodeBase64(fields["signature"],
				true, true)
		}
		parts := []string{strconv.FormatInt(int64(result.BotID), 10), ":WebAppData\n", strings.Join(signatureFields, "\n"), ""}
		if key.Error != "" || len(key.Value) != 32 || signature.Error != "" || len(signature.Value) != 64 || !ed25519Verify(Ed25519PublicKey([]byte(key.Value)), []byte(strings.Join(parts, "")), []byte(signature.Value)) {
			return result
		}
	}
	parsed := telegramInitParseInteger(fields["auth_date"],
		10, 64)
	value_60 := parsed.Error != nil
	if !value_60 {
		value_63 := fields["auth_date"]
		value_60 = strconv.FormatInt(int64(parsed.Value), 10) != value_63
	}
	if value_60 || parsed.Value <= now-300 || parsed.Value > now || !strictJsonValid(fields["user"]) {
		return result
	}
	var user InitUser
	if jsonUnmarshal([]byte(fields["user"]), &user) !=
		nil || user.ID <= 0 || user.ID > 4503599627370495 || user.IsBot {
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
	result.Digest = signingSHA256Hex([]byte(strings.Join(replay, "")))
	result.Valid = true
	return result
}

func telegramInitValidate(raw string, token string, now int64) TelegramInitIdentity {
	return telegramInitValidateWithKey(raw, token, now, "e7bf03a2fa4602af4580703d88dda5bb59f32ed8b02a56c187fe7d34caed242d")
}
