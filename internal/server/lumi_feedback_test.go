package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"mesh/internal/settings"
	"mesh/internal/telegram"
)

type supportFixture struct {
	handler  http.Handler
	database *Store
	server   *Server
	mu       sync.Mutex
	sends    []string
	models   []string
	image    []byte
	badImage bool
	failSend bool
}

func newSupportFixture(t *testing.T) *supportFixture {
	t.Helper()
	server, store, _ := testServer(t)
	fixture := &supportFixture{server: server, database: store}
	var buffer bytes.Buffer
	pixels := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	pixels.Set(1, 1, color.NRGBA{R: 90, G: 140, B: 220, A: 255})
	if err := png.Encode(&buffer, pixels); err != nil {
		t.Fatal(err)
	}
	fixture.image = buffer.Bytes()
	bot := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		fixture.mu.Lock()
		defer fixture.mu.Unlock()
		switch request.URL.Path {
		case "/botfixture-token/sendChatAction":
			if _, err := writer.Write([]byte(`{"ok":true}`)); err != nil {
				t.Error(err)
			}
		case "/botfixture-token/sendMessage":
			var payload struct {
				Text string `json:"text"`
			}
			if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
				t.Error(err)
			}
			fixture.sends = append(fixture.sends, payload.Text)
			if fixture.failSend {
				writer.WriteHeader(500)
				return
			}
			if _, err := fmt.Fprintf(writer, `{"ok":true,"result":{"message_id":%d}}`, 100+len(fixture.sends)); err != nil {
				t.Error(err)
			}
		case "/botfixture-token/getFile":
			if _, err := fmt.Fprintf(writer, `{"ok":true,"result":{"file_path":"photos/synthetic.png","file_size":%d}}`, len(fixture.image)); err != nil {
				t.Error(err)
			}
		case "/file/botfixture-token/photos/synthetic.png":
			writer.Header().Set("Content-Type", "image/png")
			if fixture.badImage {
				if _, err := writer.Write([]byte("synthetic invalid pixels")); err != nil {
					t.Error(err)
				}
			} else {
				if _, err := writer.Write(fixture.image); err != nil {
					t.Error(err)
				}
			}
		default:
			t.Errorf("unexpected Telegram method: %s", request.URL.Path)
			writer.WriteHeader(404)
		}
	}))
	model := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var payload json.RawMessage
		if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		fixture.mu.Lock()
		fixture.models = append(fixture.models, string(payload))
		fixture.mu.Unlock()
		writer.Header().Set("Content-Type", "application/json")
		if _, err := writer.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"I see the blue button. Which screen did you open before this happened?"}}]}`)); err != nil {
			t.Error(err)
		}
	}))
	oldBase, oldClient := telegram.TelegramAPIBase, telegram.TelegramHTTPClient
	telegram.TelegramAPIBase, telegram.TelegramHTTPClient = bot.URL, bot.Client()
	t.Cleanup(func() {
		telegram.TelegramAPIBase, telegram.TelegramHTTPClient = oldBase, oldClient
		bot.Close()
		model.Close()
	})
	server.Cfg.LumiBotToken = "fixture-token"
	server.Cfg.LumiWebhookSecret = "fixture-webhook"
	server.Cfg.FeedbackToken = "fixture-operator"
	server.Cfg.AdminToken = ""
	server.Cfg.ChatAPIKey = "fixture-model-key"
	server.Cfg.ChatAPIEndpoint = model.URL
	server.Cfg.ChatModel = "fixture-text"
	server.Cfg.ChatDailyLimit = 20
	server.Cfg.ChatGlobalDailyLimit = 1000
	server.Cfg.LumiFeedbackVisionModel = "fixture-vision"
	fixture.handler = server.Routes()
	return fixture
}

func (fixture *supportFixture) webhook(t *testing.T, update int, sender int64, text string, photo bool) *httptest.ResponseRecorder {
	t.Helper()
	message := map[string]any{"message_id": update, "from": map[string]any{"id": sender}, "chat": map[string]any{"id": sender, "type": "private"}, "text": text}
	if photo {
		message["text"] = ""
		message["caption"] = text
		message["photo"] = []map[string]any{{"file_id": "synthetic-photo", "width": 3, "height": 2, "file_size": len(fixture.image)}}
	}
	body, err := json.Marshal(map[string]any{"update_id": update, "message": message})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/lumi/telegram/webhook", bytes.NewReader(body))
	request.Header.Set("X-Telegram-Bot-Api-Secret-Token", "fixture-webhook")
	out := httptest.NewRecorder()
	fixture.handler.ServeHTTP(out, request)
	if out.Code != 200 {
		t.Fatalf("webhook %d: %d %s", update, out.Code, out.Body.String())
	}
	return out
}

func (fixture *supportFixture) inbox(t *testing.T, after string) ([]lumiFeedbackItem, string) {
	t.Helper()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/admin/feedback?source=telegram_support&after="+after, nil)
	request.Header.Set("X-Mesh-Admin", "fixture-operator")
	out := httptest.NewRecorder()
	fixture.handler.ServeHTTP(out, request)
	if out.Code != 200 {
		t.Fatalf("inbox: %d %s", out.Code, out.Body.String())
	}
	var page struct {
		Feedback   []lumiFeedbackItem `json:"feedback"`
		NextCursor string             `json:"next_cursor"`
	}
	if err := json.Unmarshal(out.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	return page.Feedback, page.NextCursor
}

func TestLumiFeedbackConsentConversationAndImage(t *testing.T) {
	fixture := newSupportFixture(t)
	account := newTestIdentity(t, fixture.handler, 0xc1)
	code := lumiLink(t, fixture.handler, account)
	result := lumiTelegramConsumeLink(fixture.database.Database, context.Background(), code, 1234, time.Now().Unix())
	if result.Error != nil || result.Status != "connected" {
		t.Fatal(result)
	}
	fixture.webhook(t, 1, 1234, "PRIVATE ordinary app-chat sentinel", false)
	fixture.webhook(t, 2, 1234, "/support", false)
	fixture.webhook(t, 3, 1234, "PRIVATE before consent sentinel", false)
	if items, cursor := fixture.inbox(t, "0"); len(items) != 0 || cursor != "0" || len(fixture.models) != 0 {
		t.Fatal("ordinary chat or pre-consent message became feedback")
	}
	if !strings.Contains(fixture.sends[0], "maintainer") || !strings.Contains(fixture.sends[0], "earlier Telegram") {
		t.Fatal("missing clear support privacy notice")
	}
	fixture.webhook(t, 4, 1234, "/support begin", false)
	fixture.webhook(t, 5, 1234, "The button is hard to see", true)
	fixture.webhook(t, 6, 1234, "I opened the practice screen", false)
	items, cursor := fixture.inbox(t, "0")
	if len(items) != 2 || cursor != "2" || items[0].SessionID != items[1].SessionID {
		t.Fatalf("conversation grouping/cursor: %#v %s", items, cursor)
	}
	first := items[0]
	accountRead := lumiRequest(fixture.handler, account, http.MethodGet, "/api/v1/feedback?source=telegram_support", "")
	if accountRead.Code != 403 {
		t.Fatal("ordinary account endpoint exposed support conversations")
	}
	if first.AccountID != account.UserID || first.Source != "telegram_support" || first.Project != "waozi/breeze" || first.Delivery != "delivered" || !strings.Contains(first.Context, lumiFeedbackConsent) || len(first.Attachments) != 1 {
		t.Fatalf("source scope/image metadata: %#v", first)
	}
	if len(fixture.models) != 2 {
		t.Fatal("natural model continuation missing")
	}
	for _, payload := range fixture.models {
		if strings.Contains(payload, "PRIVATE") || strings.Contains(payload, account.UserID) || strings.Contains(payload, "fixture-token") {
			t.Fatal("private history, identity or credential leaked to support model")
		}
		if !strings.Contains(payload, `"model":"fixture-vision"`) || !strings.Contains(payload, `"type":"image_url"`) || !strings.Contains(payload, "data:image/png;base64,") {
			t.Fatal("submitted image did not reach configured vision model")
		}
	}
	if !strings.Contains(fixture.models[1], items[0].Reply) || !strings.Contains(fixture.models[1], first.Message) {
		t.Fatal("support follow-up lost its prior conversation")
	}
	for _, token := range []string{"", "wrong", account.Token} {
		for _, path := range []string{"/api/v1/admin/feedback?source=telegram_support", first.Attachments[0].URL} {
			request := httptest.NewRequest(http.MethodGet, path, nil)
			request.Header.Set("X-Mesh-Admin", token)
			out := httptest.NewRecorder()
			fixture.handler.ServeHTTP(out, request)
			if out.Code != 401 {
				t.Fatalf("unauthorized feedback/image access: %d", out.Code)
			}
		}
	}
	request := httptest.NewRequest(http.MethodGet, first.Attachments[0].URL, nil)
	request.Header.Set("X-Mesh-Admin", "fixture-operator")
	out := httptest.NewRecorder()
	fixture.handler.ServeHTTP(out, request)
	if out.Code != 200 || !bytes.Equal(out.Body.Bytes(), fixture.image) || out.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("authorized image read did not preserve private pixels")
	}
	fixture.webhook(t, 7, 1234, "/end", false)
	fixture.webhook(t, 8, 1234, "PRIVATE after end sentinel", false)
	fixture.webhook(t, 5, 1234, "The button is hard to see", true)
	if len(fixture.models) != 2 {
		t.Fatal("ended session or replay invoked model")
	}
	if page, next := fixture.inbox(t, cursor); len(page) != 0 || next != cursor {
		t.Fatal("ended session/replay imported more data")
	}
	var private int
	if err := fixture.database.Database.QueryRow(`SELECT COUNT(*) FROM server_lumi_updates WHERE kind='message' AND text LIKE 'PRIVATE%'`).Scan(&private); err != nil || private != 3 {
		t.Fatalf("ordinary private route changed: %d %v", private, err)
	}
}

func TestLumiFeedbackMissingNoticeExpiryAndIsolation(t *testing.T) {
	fixture := newSupportFixture(t)
	fixture.webhook(t, 10, 1234, "/support begin", false)
	// Beginning without a delivered notice only offers the disclosure.
	fixture.webhook(t, 11, 1234, "not consented yet", false)
	fixture.webhook(t, 12, 2234, "/support begin", false)
	fixture.webhook(t, 13, 1234, "/support begin", false)
	fixture.webhook(t, 13, 1234, "/support begin", false)
	fixture.webhook(t, 14, 2234, "another private person", false)
	fixture.webhook(t, 15, 1234, "Make the labels clearer", false)
	items, _ := fixture.inbox(t, "0")
	if len(items) != 1 || items[0].Message != "Make the labels clearer" {
		t.Fatal("consent leaked across users or duplicate begin created a turn")
	}
	if _, err := fixture.database.Database.Exec(`UPDATE server_lumi_support_sessions SET expires=0 WHERE telegram_id=1234`); err != nil {
		t.Fatal(err)
	}
	fixture.webhook(t, 16, 1234, "expired private message", false)
	if len(fixture.models) != 1 {
		t.Fatal("expired support session still collected")
	}
	// A failed notice delivery cannot authorize support.
	fixture.failSend = true
	fixture.webhook(t, 17, 3234, "/support", false)
	fixture.failSend = false
	fixture.webhook(t, 18, 3234, "/support begin", false)
	fixture.webhook(t, 19, 3234, "unapproved image", true)
	if items, _ := fixture.inbox(t, "0"); len(items) != 1 {
		t.Fatal("undelivered disclosure authorized collection")
	}
}

func TestLumiFeedbackInvalidMediaUncertainDeliveryAndRecovery(t *testing.T) {
	fixture := newSupportFixture(t)
	fixture.webhook(t, 20, 1234, "/support", false)
	fixture.webhook(t, 21, 1234, "/support begin", false)
	fixture.badImage = true
	fixture.webhook(t, 22, 1234, "Broken screenshot", true)
	items, _ := fixture.inbox(t, "0")
	if len(items) != 1 || len(items[0].Attachments) != 0 || !strings.Contains(items[0].Reply, "haven't analyzed") || len(fixture.models) != 0 {
		t.Fatal("malformed image accepted or falsely analyzed")
	}
	fixture.badImage = false
	fixture.failSend = true
	fixture.webhook(t, 23, 1234, "Uncertain reply", false)
	sends := len(fixture.sends)
	fixture.webhook(t, 23, 1234, "Uncertain reply", false)
	if len(fixture.sends) != sends || len(fixture.models) != 1 {
		t.Fatal("uncertain bot reply was replayed")
	}
	fixture.failSend = false
	var session string
	if err := fixture.database.Database.QueryRow(`SELECT id FROM server_lumi_support_sessions WHERE telegram_id=1234 AND ended=0`).Scan(&session); err != nil {
		t.Fatal(err)
	}
	id := lumiFeedbackID("abandoned synthetic turn")
	if _, err := fixture.database.Database.Exec(`INSERT INTO server_lumi_support_turns(id,update_id,session_id,message,created) VALUES(?,?,?,?,?)`, id, 24, session, "Recover my feedback", time.Now().Unix()-180); err != nil {
		t.Fatal(err)
	}
	items, cursor := fixture.inbox(t, "0")
	if len(items) != 3 || cursor != "3" || items[1].Delivery != "uncertain" || items[2].Message != "Recover my feedback" {
		t.Fatal("inbox lost uncertain/abandoned feedback")
	}
	if len(fixture.sends) != sends {
		t.Fatal("operator read sent a Telegram message")
	}
	for _, after := range []string{"-1", "01", "x", "9223372036854775808"} {
		request := httptest.NewRequest(http.MethodGet, "/api/v1/admin/feedback?source=telegram_support&after="+after, nil)
		request.Header.Set("X-Mesh-Admin", "fixture-operator")
		out := httptest.NewRecorder()
		fixture.handler.ServeHTTP(out, request)
		if out.Code != 400 {
			t.Fatalf("invalid cursor accepted: %s %d", after, out.Code)
		}
	}
}

func TestLumiFeedbackVisionConfiguration(t *testing.T) {
	clearConfigEnvironment(t)
	if settings.Load().LumiFeedbackVisionModel != "" {
		t.Fatal("vision provider enabled without explicit configuration")
	}
	t.Setenv("MESH_LUMI_FEEDBACK_VISION_MODEL", "fixture-vision")
	if settings.Load().LumiFeedbackVisionModel != "fixture-vision" {
		t.Fatal("explicit vision model was not loaded")
	}
}

func TestLumiFeedbackCursorCompletionAndMissingVision(t *testing.T) {
	fixture := newSupportFixture(t)
	fixture.webhook(t, 30, 1234, "/support", false)
	fixture.webhook(t, 31, 1234, "/support begin", false)
	fixture.server.Cfg.LumiFeedbackVisionModel = ""
	fixture.webhook(t, 32, 1234, "", true)
	items, cursor := fixture.inbox(t, "0")
	if len(items) != 1 || len(items[0].Attachments) != 1 || !strings.Contains(items[0].Reply, "haven't analyzed") || len(fixture.models) != 0 {
		t.Fatal("missing vision configuration silently substituted a model or lost the image")
	}
	var session string
	if err := fixture.database.Database.QueryRow(`SELECT id FROM server_lumi_support_sessions WHERE telegram_id=1234 AND ended=0`).Scan(&session); err != nil {
		t.Fatal(err)
	}
	for _, update := range []int64{33, 34} {
		if _, err := fixture.database.Database.Exec(`INSERT INTO server_lumi_support_turns(id,update_id,session_id,message,created) VALUES(?,?,?,?,?)`, lumiFeedbackID(fmt.Sprint(update)), update, session, "Synthetic pending feedback", time.Now().Unix()); err != nil {
			t.Fatal(err)
		}
	}
	// A later input can complete first without causing the slower input to
	// disappear behind the operator's already-persisted cursor.
	if err := lumiFeedbackFinish(fixture.database.Database, lumiFeedbackID("34"), "Later completed first"); err != nil {
		t.Fatal(err)
	}
	page, next := fixture.inbox(t, cursor)
	if len(page) != 1 || page[0].ID != lumiFeedbackID("34") {
		t.Fatal("later completed input missing")
	}
	if err := lumiFeedbackFinish(fixture.database.Database, lumiFeedbackID("33"), "Earlier completed later"); err != nil {
		t.Fatal(err)
	}
	page, _ = fixture.inbox(t, next)
	if len(page) != 1 || page[0].ID != lumiFeedbackID("33") {
		t.Fatal("slower input skipped by incremental cursor")
	}
	if err := lumiFeedbackFinish(fixture.database.Database, lumiFeedbackID("33"), "Changed reply"); err == nil {
		t.Fatal("completed turn was mutable")
	}
}

func TestLumiFeedbackSessionResetPreservesQuota(t *testing.T) {
	fixture := newSupportFixture(t)
	fixture.server.Cfg.ChatDailyLimit = 1
	fixture.webhook(t, 40, 1234, "/support", false)
	fixture.webhook(t, 41, 1234, "/support begin", false)
	fixture.webhook(t, 42, 1234, "First supported issue", false)
	fixture.webhook(t, 43, 1234, "/end", false)
	fixture.webhook(t, 44, 1234, "/support", false)
	fixture.webhook(t, 45, 1234, "/support begin", false)
	fixture.webhook(t, 46, 1234, "Another supported issue", false)
	items, _ := fixture.inbox(t, "0")
	if len(items) != 2 || items[0].SessionID == items[1].SessionID || len(fixture.models) != 1 {
		t.Fatal("new support session bypassed stable per-user AI quota")
	}
	var count, used, global int
	if err := fixture.database.Database.QueryRow(`SELECT COUNT(*),SUM(used) FROM server_chat_usage WHERE account_id LIKE 'lumi-support:%'`).Scan(&count, &used); err != nil || count != 1 || used != 1 {
		t.Fatalf("support quota identity changed: count=%d used=%d error=%v", count, used, err)
	}
	if err := fixture.database.Database.QueryRow(`SELECT used FROM server_chat_usage WHERE account_id='node'`).Scan(&global); err != nil || global != 1 {
		t.Fatalf("global quota changed: used=%d error=%v", global, err)
	}
}

func TestLumiFeedbackExportFrozenAcrossDeliveryAndRestart(t *testing.T) {
	fixture := newSupportFixture(t)
	fixture.webhook(t, 50, 1234, "/support", false)
	fixture.webhook(t, 51, 1234, "/support begin", false)
	var session string
	if err := fixture.database.Database.QueryRow(`SELECT id FROM server_lumi_support_sessions WHERE telegram_id=1234 AND ended=0`).Scan(&session); err != nil {
		t.Fatal(err)
	}
	id := lumiFeedbackID("prepared synthetic turn")
	if _, err := fixture.database.Database.Exec(`INSERT INTO server_lumi_support_turns(id,update_id,session_id,message,reply,created,delivery) VALUES(?,?,?,?,?,?,'uncertain')`, id, 52, session, "Visible issue", "Prepared answer", time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	if items, cursor := fixture.inbox(t, "0"); len(items) != 0 || cursor != "0" {
		t.Fatal("pending delivery exported before frozen receipt")
	}
	if err := lumiFeedbackFinishDelivery(fixture.database.Database, id, "Prepared answer", "delivered"); err != nil {
		t.Fatal(err)
	}
	before, _ := fixture.inbox(t, "0")
	if len(before) != 1 || before[0].Delivery != "delivered" {
		t.Fatal("finalized delivery missing")
	}
	encodedBefore, _ := json.Marshal(before)
	if err := fixture.database.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenStore(fixture.database.Path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := reopened.Close(); err != nil {
			t.Error(err)
		}
	})
	fixture.database = reopened
	fixture.server.Store = reopened
	fixture.handler = fixture.server.Routes()
	after, _ := fixture.inbox(t, "0")
	encodedAfter, _ := json.Marshal(after)
	if !bytes.Equal(encodedBefore, encodedAfter) {
		t.Fatal("export changed across restart/page replay")
	}
	if err := lumiFeedbackFinishDelivery(reopened.Database, id, "Changed answer", "uncertain"); err == nil {
		t.Fatal("replayed delivery changed exported receipt")
	}
}

func TestLumiFeedbackWebhookPrivateBoundary(t *testing.T) {
	fixture := newSupportFixture(t)
	fixture.webhook(t, 60, 1234, "/support", false)
	fixture.webhook(t, 61, 1234, "/support begin", false)
	for index, value := range []struct {
		chatType, secret string
		chatID           int64
		bot              bool
	}{
		{chatType: "private", secret: "forged", chatID: 1234},
		{chatType: "group", secret: "fixture-webhook", chatID: -1234},
		{chatType: "private", secret: "fixture-webhook", chatID: 2234},
		{chatType: "private", secret: "fixture-webhook", chatID: 1234, bot: true},
	} {
		body, _ := json.Marshal(map[string]any{"update_id": 62 + index, "message": map[string]any{"message_id": 62 + index, "text": "PRIVATE rejected submission", "from": map[string]any{"id": 1234, "is_bot": value.bot}, "chat": map[string]any{"id": value.chatID, "type": value.chatType}}})
		request := httptest.NewRequest(http.MethodPost, "/api/v1/lumi/telegram/webhook", bytes.NewReader(body))
		request.Header.Set("X-Telegram-Bot-Api-Secret-Token", value.secret)
		fixture.handler.ServeHTTP(httptest.NewRecorder(), request)
	}
	fixture.webhook(t, 67, 1234, "/support@other_bot begin", false)
	if items, _ := fixture.inbox(t, "0"); len(items) != 0 || len(fixture.models) != 0 {
		t.Fatal("untrusted/group/bot/mismatched chat entered support")
	}
}
