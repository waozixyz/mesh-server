// Package telegram handles Telegram bot requests, account menus and Lumi commands.
package telegram

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"mesh/internal/dbutil"
	"mesh/internal/netutil"
	"mesh/internal/signing"
	"mesh/internal/transport"
	"mesh/internal/wire"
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

type TelegramSend struct {
	ChatId      int64           `json:"chat_id"`
	Text        string          `json:"text"`
	ReplyMarkup json.RawMessage `json:"reply_markup,omitempty"`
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
var TelegramHTTPClient *http.Client

func DeliverReply(token string, destination int64, original int64, thread int64, content string, allowSendingWithoutReply bool) MessageReceipt {
	var failed MessageReceipt
	message := TelegramReplySend{ChatId: destination, Text: content, MessageThreadId: thread, ReplyParameters: ReplyParameters{MessageId: original, AllowSendingWithoutReply: allowSendingWithoutReply}}
	encoded := wire.MarshalJSON(message)
	if encoded.Error != nil {
		return failed
	}
	parts := []string{TelegramAPIBase, "/bot", token}
	endpoint := [2]string{strings.Join(parts, ""), "/sendMessage"}
	var requestBody = strings.NewReader(string(encoded.Value))
	request := netutil.HTTPNewRequest(context.Background(), "POST", strings.Join(endpoint[:2:2], ""), io.Reader(requestBody))
	if request.Error != nil {
		return failed
	}
	request.Value.Header.Set("Content-Type", "application/json")
	received := netutil.HTTPDo(TelegramHTTPClient, request.Value)
	if received.Error != nil {
		return failed
	}
	stream := received.Value.Body
	defer dbutil.IgnoreCleanupError(stream.Close)
	bytes := transport.ReadAll(io.LimitReader(io.Reader(stream), 65537))
	var answer ReplyAnswer
	failed.HttpStatus = received.Value.StatusCode
	if bytes.Error != nil || len(bytes.Value) > 65536 || (json.Unmarshal(bytes.Value, &answer) != nil) {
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

func Nonce() string {
	var bytes [16]uint8
	if signing.RandomFill(bytes[:16:16]).Error != nil {
		return ""
	}
	return hex.EncodeToString(bytes[:16:16])
}

func WebhookTrusted(request *http.Request, secret string) bool {
	supplied := request.Header.Values("X-Telegram-Bot-Api-Secret-Token")
	return secret != "" && len(supplied) == 1 && signing.EqualText(supplied[0], secret)
}

func call(token string, method string, value any) bool {
	result := CallJSON(context.Background(), token, method, value)
	var answer TelegramAnswer
	return result.Ok && (json.Unmarshal(result.Bytes, &answer) == nil) && answer.Ok
}

func CallJSON(ctx context.Context, token string, method string, value any) BotReply {
	encoded := wire.MarshalJSON(value)
	if encoded.Error != nil {
		return BotReply{}
	}
	parts := [5]string{TelegramAPIBase, "/bot", token, "/", method}
	var requestBody = strings.NewReader(string(encoded.Value))
	request := netutil.HTTPNewRequest(ctx, "POST", strings.Join(parts[:5:5], ""), io.Reader(requestBody))
	if request.Error != nil {
		return BotReply{}
	}
	request.Value.Header.Set("Content-Type", "application/json")
	received := netutil.HTTPDo(TelegramHTTPClient, request.Value)
	if received.Error != nil {
		return BotReply{}
	}
	stream := received.Value.Body
	defer dbutil.IgnoreCleanupError(stream.Close)
	bytes := transport.ReadAll(io.LimitReader(io.Reader(stream), 65537))
	if received.Value.StatusCode != 200 || bytes.Error != nil || len(bytes.Value) > 65536 {
		return BotReply{}
	}
	return BotReply{Bytes: bytes.Value, Ok: true}
}

func Deliver(token string, destination int64, content string, draft string, canvas string) bool {
	message := TelegramSend{ChatId: destination, Text: content}
	var buttons [2]TelegramButton
	var web WebApp
	var count int32 = 0
	if draft != "" {
		yes := [2]string{"Y", draft}
		no := [2]string{"N", draft}
		yesSlot := &(buttons[0])
		var yesButton TelegramButton
		yesButton.Text = "Yes"
		yesButton.CallbackData = strings.Join(yes[:2:2], "")
		(*yesSlot) = yesButton
		noSlot := &(buttons[1])
		var noButton TelegramButton
		noButton.Text = "No"
		noButton.CallbackData = strings.Join(no[:2:2], "")
		(*noSlot) = noButton
		count = 2
	} else if canvas != "" {
		web.Url = canvas
		buttons[0] = TelegramButton{Text: "Open Inner Breeze", WebApp: &web}
		count = 1
	}
	if count > 0 {
		encoded := wire.MarshalJSON(buttons[0:count:count])
		if encoded.Error != nil {
			return false
		}
		markup := []string{"{\"inline_keyboard\":[", string(encoded.Value), "]}"}
		message.ReplyMarkup = json.RawMessage([]byte(strings.Join(markup, "")))
	}
	return call(token, "sendMessage", message)
}

func Typing(token string, destination int64) bool {
	return call(token, "sendChatAction", TelegramChatAction{ChatId: destination, Action: "typing"})
}

func AnswerCallback(token string, id string) bool {
	return call(token, "answerCallbackQuery", TelegramCallbackAnswer{CallbackQueryId: id})
}

func init() {
	TelegramHTTPClient = netutil.HTTPNewClient(10 * time.Second)
}
