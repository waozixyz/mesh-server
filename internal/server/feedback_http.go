package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"mesh/internal/authn"
	"mesh/internal/dbutil"
	"mesh/internal/transport"
)

type Feedback struct {
	AccountId    string `json:"account_id,omitempty"`
	AccountAlias string `json:"account_alias,omitempty"`
	ID           string `json:"id"`
	AppId        string `json:"app_id"`
	Title        string `json:"title"`
	Message      string `json:"message"`
	Context      string `json:"context"`
	Reply        string `json:"reply"`
	ReplyId      string `json:"reply_id,omitempty"`
	CreatedAt    string `json:"created_at"`
}

type feedbackProfile struct {
	AccountID string `json:"account_id"`
	Alias     string `json:"account_alias"`
	Icon      int    `json:"profile_icon"`
}

type FeedbackList struct {
	Profiles []feedbackProfile `json:"profiles,omitempty"`
	Feedback []Feedback        `json:"feedback"`
}

var RepliesQuery = "SELECT id,app_id,title,'','',reply,created_at FROM (SELECT id,app_id,title,reply,created_at,0 AS position FROM server_app_feedback WHERE account_id=?1 AND reply<>'' UNION ALL SELECT r.id,f.app_id,f.title,r.reply,r.created_at,r.rowid AS position FROM server_app_feedback_replies r JOIN server_app_feedback f ON f.account_id=r.account_id AND f.id=r.report_id WHERE r.account_id=?1) ORDER BY created_at,position,id LIMIT 2 OFFSET ?2"

func feedbackHTTPReplyId(value string) bool {
	if len(value) != 64 {
		return false
	}
	for index := int64(0); index < int64(len(value)); index++ {
		octet := value[index]
		digit := octet >= 48 && octet <= 57
		letter := octet >= 97 && octet <= 102
		if !digit && !letter {
			return false
		}
	}
	return true
}

func feedbackHTTPRequireOperator(service ChatService, writer http.ResponseWriter, request *http.Request) bool {
	token := service.Configuration.FeedbackToken
	if token == "" {
		token = service.Configuration.AdminToken
	}
	return authn.RequireAdmin(writer, request, token)
}

func feedbackHTTPSubmit(service ChatService, writer http.ResponseWriter, request *http.Request) {
	user := authn.BearerUser(service.Database, request, service.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		authn.Respond(writer, service.Counters, user.Authentication)
		return
	}
	received := transport.ReadJSON(writer, request, 262144)
	var input Feedback
	if received.Error != nil || (json.Unmarshal(received.Value, &input) != nil) || len(input.ID) != 64 || input.AppId != "inbe" || strings.TrimSpace(input.Title) == "" || len(input.Title) > 160 || strings.TrimSpace(input.Message) == "" || len(input.Message) > 32768 || len(input.Context) > 2048 {
		transport.WriteError(writer, 400, "invalid feedback")
		return
	}
	arguments := []any{user.Value, input.ID, input.AppId, input.Title, input.Message, input.Context, user.Value}
	written := dbutil.Exec(service.Database, request.Context(), "INSERT INTO server_app_feedback(account_id,id,app_id,title,message,context) SELECT ?1,?2,?3,?4,?5,?6 WHERE (SELECT COUNT(*) FROM server_app_feedback WHERE account_id=?7 AND created_at>=date('now'))<20 ON CONFLICT(account_id,id) DO NOTHING", arguments)
	if written.Error != nil {
		transport.WriteError(writer, 503, "feedback unavailable")
		return
	}
	var exists int64 = 0
	destinations := [1]any{&exists}
	row := service.Database.QueryRowContext(request.Context(), "SELECT COUNT(*) FROM server_app_feedback WHERE account_id=?1 AND id=?2", arguments[:2:2]...)
	if row.Scan(destinations[:1:1]...) != nil || exists != 1 {
		transport.WriteError(writer, 429, "daily feedback allowance reached")
		return
	}
	transport.WriteJSON(writer, 200, input.ID)
}

func feedbackHTTPList(service ChatService, writer http.ResponseWriter, request *http.Request, admin bool) {
	if request.URL.Query().Get("source") == "telegram_support" {
		if !admin {
			transport.WriteError(writer, 403, "operator feedback access required")
			return
		}
		lumiFeedbackInbox(service, writer, request)
		return
	}
	user := ""
	if admin {
		if !feedbackHTTPRequireOperator(service, writer, request) {
			return
		}
	} else {
		authenticated := authn.BearerUser(service.Database, request, service.Configuration.TokenSecret)
		if authenticated.Authentication.Error != nil || authenticated.Authentication.Status != 0 {
			authn.Respond(writer, service.Counters, authenticated.Authentication)
			return
		}
		user = authenticated.Value
	}
	arguments := [1]any{user}
	query := "SELECT f.id,f.app_id,f.title,f.message,f.context,COALESCE((SELECT r.reply FROM server_app_feedback_replies r WHERE r.account_id=f.account_id AND r.report_id=f.id ORDER BY r.created_at DESC,r.rowid DESC LIMIT 1),f.reply),f.created_at FROM server_app_feedback f WHERE f.account_id=?1 ORDER BY f.created_at DESC,f.id DESC LIMIT 100"
	pageArguments := [2]any{user, "0"}
	replies := !admin && request.URL.Query().Get("replies") == "1"
	if replies {
		offset := request.URL.Query().Get("offset")
		if len(offset) > 6 {
			transport.WriteError(writer, 400, "invalid feedback offset")
			return
		}
		for index := int64(0); index < int64(len(offset)); index++ {
			octet := offset[index]
			if octet < 48 || octet > 57 {
				transport.WriteError(writer, 400, "invalid feedback offset")
				return
			}
		}
		if offset != "" {
			pageArguments[1] = offset
		}
		query = "SELECT id,app_id,title,'','',reply,created_at FROM (SELECT id,app_id,title,reply,created_at,0 AS position FROM server_app_feedback WHERE account_id=?1 AND reply<>'' UNION ALL SELECT r.id,f.app_id,f.title,r.reply,r.created_at,r.rowid AS position FROM server_app_feedback_replies r JOIN server_app_feedback f ON f.account_id=r.account_id AND f.id=r.report_id WHERE r.account_id=?1) ORDER BY created_at,position,id LIMIT 2 OFFSET ?2"
	}
	if admin {
		query = "SELECT f.id,f.app_id,f.title,f.message,f.context,COALESCE((SELECT r.reply FROM server_app_feedback_replies r WHERE r.account_id=f.account_id AND r.report_id=f.id ORDER BY r.created_at DESC,r.rowid DESC LIMIT 1),f.reply),f.created_at,f.account_id,COALESCE(u.alias,'') FROM server_app_feedback f LEFT JOIN server_users u ON u.user_id_hash=f.account_id ORDER BY f.created_at DESC,f.id DESC LIMIT 100"
	}
	var requestContext = request.Context()
	var queryArgs []any
	if admin {
		queryArgs = arguments[:0:0]
	} else {
		var pageArgs []any
		if replies {
			pageArgs = pageArguments[:2:2]
		} else {
			pageArgs = arguments[:1:1]
		}
		queryArgs = pageArgs
	}
	queried := dbutil.Query(service.Database, requestContext, query, queryArgs)
	if queried.Error != nil {
		transport.WriteError(writer, 503, "feedback unavailable")
		return
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	var value FeedbackList
	for rows.Next() {
		var item Feedback
		destinations := [9]any{&item.ID, &item.AppId, &item.Title, &item.Message, &item.Context, &item.Reply, &item.CreatedAt, &item.AccountId, &item.AccountAlias}
		var scanArgs []any
		if admin {
			scanArgs = destinations[:9:9]
		} else {
			scanArgs = destinations[:7:7]
		}
		if rows.Scan(scanArgs...) != nil {
			transport.WriteError(writer, 503, "feedback unavailable")
			return
		}
		value.Feedback = append(value.Feedback, item)
	}
	if rows.Err() != nil {
		transport.WriteError(writer, 503, "feedback unavailable")
		return
	}
	// Refresh portraits independently of report pagination and Telegram cursors.
	if admin {
		if lumiFeedbackSchema(service.Database, requestContext) != nil {
			transport.WriteError(writer, 503, "feedback profiles unavailable")
			return
		}
		profiles, err := service.Database.QueryContext(requestContext, `SELECT u.user_id_hash,COALESCE(u.alias,''),u.profile_icon FROM server_users u
   JOIN (SELECT account_id FROM server_app_feedback UNION SELECT s.account_id FROM server_lumi_support_sessions s JOIN server_lumi_support_turns t ON t.session_id=s.id WHERE t.cursor IS NOT NULL) p ON p.account_id=u.user_id_hash`)
		if err != nil {
			transport.WriteError(writer, 503, "feedback profiles unavailable")
			return
		}
		defer dbutil.IgnoreCleanupError(profiles.Close)
		for profiles.Next() {
			var profile feedbackProfile
			if profiles.Scan(&profile.AccountID, &profile.Alias, &profile.Icon) != nil {
				transport.WriteError(writer, 503, "feedback profiles unavailable")
				return
			}
			value.Profiles = append(value.Profiles, profile)
		}
		if profiles.Err() != nil {
			transport.WriteError(writer, 503, "feedback profiles unavailable")
			return
		}
	}
	transport.WriteJSON(writer, 200, value)
}

func feedbackHTTPAddReply(service ChatService, writer http.ResponseWriter, request *http.Request, input Feedback) {
	arguments := []any{input.AccountId, input.ID, input.ReplyId, input.Reply}
	written := dbutil.Exec(service.Database, request.Context(), "INSERT INTO server_app_feedback_replies(account_id,report_id,id,reply) SELECT ?1,?2,?3,?4 WHERE EXISTS(SELECT 1 FROM server_app_feedback WHERE account_id=?1 AND id=?2) ON CONFLICT(account_id,id) DO NOTHING", arguments)
	if written.Error != nil {
		transport.WriteError(writer, 503, "feedback unavailable")
		return
	}
	report := ""
	reply := ""
	destinations := [2]any{&report, &reply}
	keys := []any{input.AccountId, input.ReplyId}
	row := service.Database.QueryRowContext(request.Context(), "SELECT report_id,reply FROM server_app_feedback_replies WHERE account_id=?1 AND id=?2", keys...)
	scanned := row.Scan(destinations[:2:2]...)
	if errors.Is(scanned, sql.ErrNoRows) {
		transport.WriteError(writer, 404, "feedback not found")
		return
	}
	if scanned != nil {
		transport.WriteError(writer, 503, "feedback unavailable")
		return
	}
	if report != input.ID || reply != input.Reply {
		transport.WriteError(writer, 409, "reply ID already used")
		return
	}
	transport.WriteJSON(writer, 200, input.ID)
}

func feedbackHTTPReply(service ChatService, writer http.ResponseWriter, request *http.Request) {
	if !feedbackHTTPRequireOperator(service, writer, request) {
		return
	}
	received := transport.ReadJSON(writer, request, 8192)
	var input Feedback
	if received.Error != nil || (json.Unmarshal(received.Value, &input) != nil) || len(input.ID) != 64 || len(input.AccountId) != 64 || strings.TrimSpace(input.Reply) == "" || len(input.Reply) > 4096 || input.ReplyId != "" && !feedbackHTTPReplyId(input.ReplyId) {
		transport.WriteError(writer, 400, "invalid feedback reply")
		return
	}
	if input.ReplyId != "" {
		feedbackHTTPAddReply(service, writer, request, input)
		return
	}
	arguments := []any{input.Reply, input.ID, input.AccountId}
	written := dbutil.Exec(service.Database, request.Context(), "UPDATE server_app_feedback SET reply=?1 WHERE id=?2 AND account_id=?3", arguments)
	if written.Error != nil {
		transport.WriteError(writer, 503, "feedback unavailable")
		return
	}
	affected := dbutil.RowsAffected(written.Value)
	if affected.Error != nil || affected.Value == 0 {
		transport.WriteError(writer, 404, "feedback not found")
		return
	}
	transport.WriteJSON(writer, 200, input.ID)
}
