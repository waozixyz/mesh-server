package main

import (
	"strings"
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

type FeedbackList struct {
	Feedback []Feedback `json:"feedback"`
}

var RepliesQuery = "SELECT id,app_id,title,'','',reply,created_at FROM (SELECT id,app_id,title,reply,created_at,0 AS position FROM server_app_feedback WHERE account_id=?1 AND reply<>'' UNION ALL SELECT r.id,f.app_id,f.title,r.reply,r.created_at,r.rowid AS position FROM server_app_feedback_replies r JOIN server_app_feedback f ON f.account_id=r.account_id AND f.id=r.report_id WHERE r.account_id=?1) ORDER BY created_at,position,id LIMIT 2 OFFSET ?2"

func feedbackHttpReplyId(value string) bool {
	if len(value) != 64 {
		return false
	}
	for it_index := int64(0); it_index < int64(len(value)); it_index++ {
		octet := value[it_index]
		digit := octet >= 48 && octet <= 57
		letter := octet >= 97 && octet <= 102
		if !digit && !letter {
			return false
		}
	}
	return true
}

func feedbackHttpRequireOperator(service chatChat, writer ResponseWriter, request *Request) bool {
	token := service.Configuration.FeedbackToken
	if token == "" {
		token = service.Configuration.AdminToken
	}
	return httpAuthRequireAdmin(writer, request, token)
}

func feedbackHttpSubmit(service chatChat, writer ResponseWriter, request *Request) {
	user := httpAuthBearerUser(service.Database, request, service.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		httpAuthRespond(writer, service.Counters, user.Authentication)
		return
	}
	received := httpBodyReadJSON(writer, request, 262144)
	var input Feedback
	if received.Error != nil || (jsonUnmarshal(received.Value, &input) !=
		nil) || len(input.ID) != 64 || input.AppId != "inbe" || strings.TrimSpace(input.Title) == "" || len(input.Title) > 160 || strings.TrimSpace(input.Message) == "" || len(input.Message) > 32768 || len(input.Context) > 2048 {
		responseError(writer, 400, "invalid feedback")
		return
	}
	arguments := []any{user.Value, input.ID, input.AppId, input.Title, input.Message, input.Context, user.Value}
	written := sqlExec(service.Database, httpContext(request), "INSERT INTO server_app_feedback(account_id,id,app_id,title,message,context) SELECT ?1,?2,?3,?4,?5,?6 WHERE (SELECT COUNT(*) FROM server_app_feedback WHERE account_id=?7 AND created_at>=date('now'))<20 ON CONFLICT(account_id,id) DO NOTHING", arguments)
	if written.Error != nil {
		responseError(writer, 503, "feedback unavailable")
		return
	}
	var exists int64 = 0
	destinations := [1]any{&exists}
	row := sqlQueryRow(service.Database, httpContext(request), "SELECT COUNT(*) FROM server_app_feedback WHERE account_id=?1 AND id=?2", arguments[:2:2])
	if sqlScanRow(row, destinations[:1:1]) !=
		nil || exists != 1 {
		responseError(writer, 429, "daily feedback allowance reached")
		return
	}
	responseJSON(writer, 200, input.ID)
}

func feedbackHttpList(service chatChat, writer ResponseWriter, request *Request, admin bool) {
	user := ""
	if admin {
		if !feedbackHttpRequireOperator(service, writer, request) {
			return
		}
	} else {
		authenticated := httpAuthBearerUser(service.Database, request, service.Configuration.TokenSecret)
		if authenticated.Authentication.Error != nil || authenticated.Authentication.Status != 0 {
			httpAuthRespond(writer, service.Counters, authenticated.Authentication)
			return
		}
		user = authenticated.Value
	}
	arguments := [1]any{user}
	query := "SELECT f.id,f.app_id,f.title,f.message,f.context,COALESCE((SELECT r.reply FROM server_app_feedback_replies r WHERE r.account_id=f.account_id AND r.report_id=f.id ORDER BY r.created_at DESC,r.rowid DESC LIMIT 1),f.reply),f.created_at FROM server_app_feedback f WHERE f.account_id=?1 ORDER BY f.created_at DESC,f.id DESC LIMIT 100"
	page_arguments := [2]any{user, "0"}
	replies := !admin && urlValue(urlQuery(httpRequestURL(request)), "replies") == "1"
	if replies {
		offset := urlValue(urlQuery(httpRequestURL(request)), "offset")
		if len(offset) > 6 {
			responseError(writer, 400, "invalid feedback offset")
			return
		}
		for it_index := int64(0); it_index < int64(len(offset)); it_index++ {
			octet := offset[it_index]
			if octet < 48 || octet > 57 {
				responseError(writer, 400, "invalid feedback offset")
				return
			}
		}
		if offset != "" {
			page_arguments[1] = offset
		}
		query = "SELECT id,app_id,title,'','',reply,created_at FROM (SELECT id,app_id,title,reply,created_at,0 AS position FROM server_app_feedback WHERE account_id=?1 AND reply<>'' UNION ALL SELECT r.id,f.app_id,f.title,r.reply,r.created_at,r.rowid AS position FROM server_app_feedback_replies r JOIN server_app_feedback f ON f.account_id=r.account_id AND f.id=r.report_id WHERE r.account_id=?1) ORDER BY created_at,position,id LIMIT 2 OFFSET ?2"
	}
	if admin {
		query = "SELECT f.id,f.app_id,f.title,f.message,f.context,COALESCE((SELECT r.reply FROM server_app_feedback_replies r WHERE r.account_id=f.account_id AND r.report_id=f.id ORDER BY r.created_at DESC,r.rowid DESC LIMIT 1),f.reply),f.created_at,f.account_id,COALESCE(u.alias,'') FROM server_app_feedback f LEFT JOIN server_users u ON u.user_id_hash=f.account_id ORDER BY f.created_at DESC,f.id DESC LIMIT 100"
	}
	var value_6 = httpContext(request)
	var value_7 []any
	if admin {
		value_7 = arguments[:0:0]
	} else {
		var value_8 []any
		if replies {
			value_8 = page_arguments[:2:2]
		} else {
			value_8 = arguments[:1:1]
		}
		value_7 = value_8
	}
	queried := sqlQuery(service.Database, value_6, query, value_7)
	if queried.Error != nil {
		responseError(writer, 503, "feedback unavailable")
		return
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	var value FeedbackList
	for sqlNext(rows) {
		var item Feedback
		destinations := [9]any{&item.ID, &item.AppId, &item.Title, &item.Message, &item.Context, &item.Reply, &item.CreatedAt, &item.AccountId, &item.AccountAlias}
		var value_10 []any
		if admin {
			value_10 = destinations[:9:9]
		} else {
			value_10 = destinations[:7:7]
		}
		if sqlScanRows(rows, value_10) !=
			nil {
			responseError(writer, 503, "feedback unavailable")
			return
		}
		value.Feedback = append(value.Feedback, item)
	}
	if sqlRowsError(rows) !=
		nil {
		responseError(writer, 503, "feedback unavailable")
		return
	}
	responseJSON(writer, 200, value)
}

func feedbackHttpAddReply(service chatChat, writer ResponseWriter, request *Request, input Feedback) {
	arguments := []any{input.AccountId, input.ID, input.ReplyId, input.Reply}
	written := sqlExec(service.Database, httpContext(request), "INSERT INTO server_app_feedback_replies(account_id,report_id,id,reply) SELECT ?1,?2,?3,?4 WHERE EXISTS(SELECT 1 FROM server_app_feedback WHERE account_id=?1 AND id=?2) ON CONFLICT(account_id,id) DO NOTHING", arguments)
	if written.Error != nil {
		responseError(writer, 503, "feedback unavailable")
		return
	}
	report := ""
	reply := ""
	destinations := [2]any{&report, &reply}
	keys := []any{input.AccountId, input.ReplyId}
	row := sqlQueryRow(service.Database, httpContext(request), "SELECT report_id,reply FROM server_app_feedback_replies WHERE account_id=?1 AND id=?2", keys)
	scanned := sqlScanRow(row, destinations[:2:2])
	if errorsIs(scanned, sqlNoRows()) {
		responseError(writer, 404, "feedback not found")
		return
	}
	if scanned != nil {
		responseError(writer, 503, "feedback unavailable")
		return
	}
	if report != input.ID || reply != input.Reply {
		responseError(writer, 409, "reply ID already used")
		return
	}
	responseJSON(writer, 200, input.ID)
}

func feedbackHttpReply(service chatChat, writer ResponseWriter, request *Request) {
	if !feedbackHttpRequireOperator(service, writer, request) {
		return
	}
	received := httpBodyReadJSON(writer, request, 8192)
	var input Feedback
	if received.Error != nil || (jsonUnmarshal(received.Value, &input) !=
		nil) || len(input.ID) != 64 || len(input.AccountId) != 64 || strings.TrimSpace(input.Reply) == "" || len(input.Reply) > 4096 || input.ReplyId != "" && !feedbackHttpReplyId(input.ReplyId) {
		responseError(writer, 400, "invalid feedback reply")
		return
	}
	if input.ReplyId != "" {
		feedbackHttpAddReply(service, writer, request, input)
		return
	}
	arguments := []any{input.Reply, input.ID, input.AccountId}
	written := sqlExec(service.Database, httpContext(request), "UPDATE server_app_feedback SET reply=?1 WHERE id=?2 AND account_id=?3", arguments)
	if written.Error != nil {
		responseError(writer, 503, "feedback unavailable")
		return
	}
	affected := sqlRowsAffected(written.Value)
	if affected.Error != nil || affected.Value == 0 {
		responseError(writer, 404, "feedback not found")
		return
	}
	responseJSON(writer, 200, input.ID)
}
