package main

import (
	"encoding/hex"
	"encoding/json"
	"strings"
)

type TelegramAnswer struct {
	Ok bool `json:"ok"`
}

type WebApp struct {
	Url string `json:"url"`
}

type TelegramButton struct {
	Text         string  `json:"text"`
	CallbackData string  `json:"callback_data,omitempty"`
	WebApp       *WebApp `json:"web_app,omitempty"`
}

type KeyboardJSON = json.RawMessage

type TelegramSend struct {
	ChatId      int64        `json:"chat_id"`
	Text        string       `json:"text"`
	ReplyMarkup KeyboardJSON `json:"reply_markup,omitempty"`
}

type TelegramChatAction struct {
	ChatId int64  `json:"chat_id"`
	Action string `json:"action"`
}

type TelegramCallbackAnswer struct {
	CallbackQueryId string `json:"callback_query_id"`
}

type ReplyParameters struct {
	MessageId                int64 `json:"message_id"`
	AllowSendingWithoutReply bool  `json:"allow_sending_without_reply"`
}

type TelegramReplySend struct {
	ChatId          int64           `json:"chat_id"`
	Text            string          `json:"text"`
	MessageThreadId int64           `json:"message_thread_id,omitempty"`
	ReplyParameters ReplyParameters `json:"reply_parameters"`
}

type MessageReceipt struct {
	MessageId  int64  `json:"message_id"`
	HttpStatus int    `json:"-"`
	ErrorCode  int    `json:"-"`
	Reason     string `json:"-"`
}

type ReplyAnswer struct {
	Ok          bool           `json:"ok"`
	Result      MessageReceipt `json:"result"`
	ErrorCode   int            `json:"error_code"`
	Description string         `json:"description"`
}

type BotReply struct {
	Bytes []byte
	Ok    bool
}

var TelegramAPIBase = "https://api.telegram.org"
var TelegramHTTPClient *Client

func telegramTransportDeliverReply(token string, destination int64, original int64, thread int64, content string, allowSendingWithoutReply bool) MessageReceipt {
	var failed MessageReceipt
	value_0 := TelegramReplySend{ChatId: destination, Text: content, MessageThreadId: thread, ReplyParameters: ReplyParameters{MessageId: original, AllowSendingWithoutReply: allowSendingWithoutReply}}
	encoded := jsonMarshal(value_0)
	if encoded.Error != nil {
		return failed
	}
	parts := []string{TelegramAPIBase, "/bot", token}
	endpoint := [2]string{strings.Join(parts, ""), "/sendMessage"}
	var value_4 = strings.NewReader(string(encoded.Value))
	request := httpNewRequest(contextBackground(), "POST", strings.Join(endpoint[:2:2], ""), Reader(value_4))
	if request.Error != nil {
		return failed
	}
	httpSetHeader(httpHeaders(request.Value), "Content-Type", "application/json")
	received := httpDo(TelegramHTTPClient, request.Value)
	if received.Error != nil {
		return failed
	}
	stream := httpResponseBody(received.Value)
	defer ignoreCleanupError(stream.Close)
	bytes := ioReadAll(ioLimitReader(Reader(stream), 65537))
	var answer ReplyAnswer
	failed.HttpStatus = httpStatusCode(received.Value)
	if bytes.Error != nil || len(bytes.Value) > 65536 || (jsonUnmarshal(bytes.Value, &answer) !=
		nil) {
		return failed
	}
	failed.ErrorCode = answer.ErrorCode
	if failed.HttpStatus != 200 || !answer.Ok {
		failed.Reason = "telegram_rejected"
		if strings.Contains(answer.Description, "reply") {
			failed.Reason = "reply_unavailable"
		}
		if strings.Contains(answer.Description, "thread") {
			failed.Reason = "thread_unavailable"
		}
		if strings.Contains(answer.Description, "chat not found") {
			failed.Reason = "chat_unavailable"
		}
		if strings.Contains(answer.Description, "rights") {
			failed.Reason = "permissions"
		}
		if strings.Contains(answer.Description, "text is empty") {
			failed.Reason = "empty_text"
		}
		if strings.Contains(answer.Description, "blocked") || strings.Contains(answer.Description, "kicked") {
			failed.Reason = "membership"
		}
		return failed
	}
	return answer.Result
}

func telegramTransportNonce() string {
	var bytes [16]uint8
	if randomFill(bytes[:16:16]).
		Error != nil {
		return ""
	}
	return hex.EncodeToString(bytes[:16:16])
}

func telegramTransportWebhookTrusted(request *Request, secret string) bool {
	supplied := httpHeaders(request).Values("X-Telegram-Bot-Api-Secret-Token")
	return secret != "" && len(supplied) == 1 && constantTimeConstantTimeTextEqual(supplied[0], secret)

}

func telegramTransportCall(token string, method string, value any) bool {
	result := telegramTransportCallJSON(contextBackground(), token, method, value)
	var answer TelegramAnswer
	return result.Ok && (jsonUnmarshal(result.Bytes, &answer) ==
		nil) && answer.Ok
}

func telegramTransportCallJSON(ctx Context, token string, method string, value any) BotReply {
	encoded := jsonMarshal(value)
	if encoded.Error != nil {
		return BotReply{}
	}
	parts := [5]string{TelegramAPIBase, "/bot", token, "/", method}
	var value_1 = strings.NewReader(string(encoded.Value))
	request := httpNewRequest(ctx, "POST", strings.Join(parts[:5:5], ""), Reader(value_1))
	if request.Error != nil {
		return BotReply{}
	}
	httpSetHeader(httpHeaders(request.Value), "Content-Type", "application/json")
	received := httpDo(TelegramHTTPClient, request.Value)
	if received.Error != nil {
		return BotReply{}
	}
	stream := httpResponseBody(received.Value)
	defer ignoreCleanupError(stream.Close)
	bytes := ioReadAll(ioLimitReader(Reader(stream), 65537))
	if httpStatusCode(received.Value) != 200 || bytes.Error != nil || len(bytes.Value) > 65536 {
		return BotReply{}
	}
	return BotReply{Bytes: bytes.Value, Ok: true}
}

func telegramTransportDeliver(token string, destination int64, content string, draft string, canvas string) bool {
	message := TelegramSend{ChatId: destination, Text: content}
	var buttons [2]TelegramButton
	var web WebApp
	var count int32 = 0
	if draft != "" {
		yes := [2]string{"Y", draft}
		no := [2]string{"N", draft}
		value_2 := &(buttons[0])
		var value_3 TelegramButton
		value_3.Text = "Yes"
		value_3.CallbackData = strings.Join(yes[:2:2], "")
		(*value_2) = value_3
		value_5 := &(buttons[1])
		var value_6 TelegramButton
		value_6.Text = "No"
		value_6.CallbackData = strings.Join(no[:2:2], "")
		(*value_5) = value_6
		count = 2
	} else if canvas != "" {
		web.Url = canvas
		buttons[0] = TelegramButton{Text: "Open Inner Breeze", WebApp: &web}
		count = 1
	}
	if count > 0 {
		encoded := jsonMarshal(buttons[0:count:count])
		if encoded.Error != nil {
			return false
		}
		markup := []string{"{\"inline_keyboard\":[", string(encoded.Value), "]}"}
		message.ReplyMarkup = KeyboardJSON([]byte(strings.Join(markup, "")))
	}
	return telegramTransportCall(token, "sendMessage", message)
}

func telegramTransportTyping(token string, destination int64) bool {
	return telegramTransportCall(token, "sendChatAction", TelegramChatAction{ChatId: destination, Action: "typing"})
}

func telegramTransportAnswerCallback(token string, id string) bool {
	return telegramTransportCall(token, "answerCallbackQuery", TelegramCallbackAnswer{CallbackQueryId: id})
}

func init() {
	TelegramHTTPClient = httpNewClient(Duration(10000000000))
}
