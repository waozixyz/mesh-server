package server

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"time"

	"mesh/internal/dbutil"
	"mesh/internal/telegram"
	"mesh/internal/transport"
)

type lumiGroupDecision struct {
	Model bool
	Reply string
}

var Address *regexp.Regexp
var AppTopic *regexp.Regexp
var AppActivity *regexp.Regexp
var PrivateAction *regexp.Regexp
var HomeQuestion *regexp.Regexp
var SocialGreeting *regexp.Regexp

func lumiGroupDecide(input string, replying bool) lumiGroupDecision {
	var result lumiGroupDecision
	parsed := telegram.LumiCommandsParse(input)
	if parsed.Foreign {
		return result
	}
	directed := replying || Address.MatchString(input)
	related := AppTopic.MatchString(input) || directed && AppActivity.MatchString(input)
	if !directed && !related {
		return result
	}
	if PrivateAction.MatchString(input) || (directed && parsed.Name != "" && parsed.Name != "start" && parsed.Name != "help" && parsed.Name != "app" && parsed.Name != "history") {
		result.Reply = "I can't access anyone's Inner Breeze account in a group chat. Use your connected private chat with me or open Inner Breeze for personal tasks, habits and diary entries."
		return result
	}
	if directed && HomeQuestion.MatchString(input) {
		result.Reply = "I live in Inner Breeze 🌿 I'm its companion, so I don't have a physical home."
		return result
	}
	if related {
		result.Model = true
		return result
	}
	if parsed.Name == "start" || parsed.Name == "help" || parsed.Name == "app" || parsed.Name == "history" || SocialGreeting.MatchString(input) {
		result.Reply = "Hi 🌿 I'm Lumi, the Inner Breeze companion. I can help with breathing, habits, journaling and using the app. Your account is available only in your connected private chat or inside Inner Breeze."
		return result
	}
	result.Reply = "I'm Lumi, the Inner Breeze companion 🌿 I can help with Inner Breeze, breathing, habits and journaling. I'll leave other topics to the group."
	return result
}

func lumiGroupHandle(service ChatService, writer http.ResponseWriter, request *http.Request, update int64, destination int64, owner int64, message int64, thread int64, input string, replyBot int64) {
	configuration := service.Configuration
	if configuration.LumiGroupID >= 0 || destination != configuration.LumiGroupID || owner <= 0 || update <= 0 || message <= 0 || len(input) == 0 || len(input) > 4096 {
		transport.WriteJSON(writer, 200, true)
		return
	}
	bot := telegramInitBotID(configuration.LumiBotToken)
	decision := lumiGroupDecide(input, bot > 0 && replyBot == bot)
	if !decision.Model && decision.Reply == "" {
		transport.WriteJSON(writer, 200, true)
		return
	}
	ctx := request.Context()
	created := dbutil.Exec(service.Database, ctx, "CREATE TABLE IF NOT EXISTS server_lumi_group_deliveries(update_id INTEGER PRIMARY KEY,chat_id INTEGER NOT NULL,source_message INTEGER NOT NULL,state TEXT NOT NULL,message_id INTEGER NOT NULL DEFAULT 0,created INTEGER NOT NULL,UNIQUE(chat_id,source_message))", nil)
	if created.Error != nil {
		transport.WriteError(writer, 503, "group receipt unavailable")
		return
	}
	arguments := []any{update, destination, message, time.Now().Unix()}
	claimed := dbutil.Exec(service.Database, ctx, "INSERT OR IGNORE INTO server_lumi_group_deliveries(update_id,chat_id,source_message,state,created) VALUES(?1,?2,?3,'claimed',?4)", arguments)
	if claimed.Error != nil {
		transport.WriteError(writer, 503, "group receipt unavailable")
		return
	}
	affected := dbutil.RowsAffected(claimed.Value)
	if affected.Error != nil {
		transport.WriteError(writer, 503, "group receipt unavailable")
		return
	}
	if affected.Value == 0 {
		transport.WriteJSON(writer, 200, true)
		return
	}
	content := decision.Reply
	if decision.Model {
		telegram.Typing(configuration.LumiBotToken, destination)
		content = chatGroupReply(service, writer, request, input)
	}
	delivered := telegram.DeliverReply(configuration.LumiBotToken, destination, message, thread, content, true)
	state := ""
	if delivered.MessageId > 0 {
		state = "delivered"
	} else {
		state = "uncertain"
	}
	if delivered.MessageId == 0 {
		if delivered.ErrorCode >= 400 && delivered.ErrorCode < 500 {
			state = "rejected"
		}
		fmt.Printf("Lumi group delivery failed: http=%d api=%d reason=%s\n", delivered.HttpStatus, delivered.ErrorCode, delivered.Reason)
	}
	saved := []any{update, state, delivered.MessageId}
	dbutil.Exec(service.Database, context.Background(), "UPDATE server_lumi_group_deliveries SET state=?2,message_id=?3 WHERE update_id=?1", saved)
	transport.WriteJSON(writer, 200, true)
}

func init() {
	Address = regexp.MustCompile("(?i)(^|[ \t\r\n])@inlumi_bot($|[ \t\r\n,!.?:;])|^/[a-z_]+@inlumi_bot($|[ \t\r\n])|^(?:(?:hi|hey|hello|yo|thanks|thank you)[ ,!.\t]*)?lumi($|[ ,!.?:;\t\r\n])|\\b(?:you|your|u)\\b[^\r\n]{0,160}[ ,\t]+lumi[ !?.]*$|,[ \t]*lumi[ !?.]*$")
}

func init() {
	AppTopic = regexp.MustCompile("(?i)\\b(?:inner[ \t_-]*breeze|inbe)\\b")
}

func init() {
	AppActivity = regexp.MustCompile(`(?i)\b(?:breath(?:e|ing|work)?|meditat(?:e|ion|ing)|mindful(?:ness)?|habits?|streaks?|journals?|journaling|diary|diaries|practices?)\b`)
}

func init() {
	PrivateAction = regexp.MustCompile(`(?i)\b(?:show|read|list|fetch|get|access|display|delete|remove|edit)\s+(?:me\s+)?(?:my|our)\s+(?:inner\s+breeze\s+)?(?:account|tasks?|todos?|habits?|diary|journal|progress|streaks?|settings|data)\b|\bwhat\s+(?:are|is)\s+my\s+(?:tasks?|habits?|progress|streaks?)\b|^(?:(?:@inlumi_bot|lumi)[,: ]*)?(?:please\s+)?(?:add|create|delete|remove|edit|complete|mark|record|save|change|set)\b.{0,100}\b(?:tasks?|todos?|habits?|diary|journals?|settings|account)\b`)
}

func init() {
	HomeQuestion = regexp.MustCompile(`(?i)\b(?:where\s+(?:do\s+you\s+live|are\s+you(?:\s+from|\s+based)?)|your\s+(?:home|location)|do\s+you\s+(?:live|have\s+a\s+home))\b`)
}

func init() {
	SocialGreeting = regexp.MustCompile(`(?i)\b(?:hi|hey|hello|thanks|thank\s+you|pleasure|nice\s+to\s+meet|doing\s+(?:well|good|great)|how\s+are\s+you)\b`)
}
