package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/abhinavxd/libredesk/internal/automation"
	"github.com/abhinavxd/libredesk/internal/conversation"
	"github.com/abhinavxd/libredesk/internal/inbox"
	"github.com/abhinavxd/libredesk/internal/kieapi"
	"github.com/abhinavxd/libredesk/internal/media"
	localfs "github.com/abhinavxd/libredesk/internal/media/stores/localfs"
	"github.com/abhinavxd/libredesk/internal/setting"
	"github.com/abhinavxd/libredesk/internal/testutil"
	"github.com/abhinavxd/libredesk/internal/user"
	"github.com/abhinavxd/libredesk/internal/ws"
	"github.com/jmoiron/sqlx"
	"github.com/knadh/go-i18n"
	"github.com/valyala/fasthttp"
	"github.com/zerodha/fastglue"
	"github.com/zerodha/logf"
)

func TestMain(m *testing.M) {
	if os.Getenv("LIBREDESK_TEST_DB_DSN") == "" {
		_ = os.Setenv("LIBREDESK_TEST_DB_DSN", "postgres://libredesk:libredesk@127.0.0.1:5432/libredesk?sslmode=disable&connect_timeout=3")
	}
	os.Exit(m.Run())
}

func newKieAPIApp(t *testing.T, handler http.HandlerFunc) (*App, *sqlx.DB) {
	t.Helper()
	db := testutil.NewDB(t, "kieapi_"+strings.ToLower(sanitizeTestName(t.Name()))[len(sanitizeTestName(t.Name()))-10:])
	db.MustExec(`INSERT INTO users (type, email, first_name, last_name) VALUES ('agent', 'System', 'System', '')`)

	lo := logf.New(logf.Opts{Level: logf.FatalLevel})
	raw, err := os.ReadFile(filepath.Join("..", "i18n", "en-US.json"))
	if err != nil {
		t.Fatal(err)
	}
	lang, err := i18n.New(raw)
	if err != nil {
		t.Fatal(err)
	}
	inboxMgr, err := inbox.New(&lo, db, lang, "0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	userMgr, err := user.New(lang, user.Opts{DB: db, Lo: &lo, Webhook: noWebhooks{}})
	if err != nil {
		t.Fatal(err)
	}
	settings, err := setting.New(setting.Opts{DB: db, Lo: &lo, EncryptionKey: "0123456789abcdef0123456789abcdef"})
	if err != nil {
		t.Fatal(err)
	}
	engine, err := automation.New(automation.Opts{DB: db, Lo: &lo, I18n: lang})
	if err != nil {
		t.Fatal(err)
	}
	store, err := localfs.New(localfs.Opts{
		UploadPath: t.TempDir(),
		UploadURI:  "/uploads",
		RootURL:    func() string { return "http://localhost" },
		SigningKey: "0123456789abcdef0123456789abcdef",
		Expiry:     time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	mediaMgr, err := media.New(media.Opts{Store: store, Lo: &lo, DB: db, I18n: lang, RootURL: func() string { return "http://localhost" }})
	if err != nil {
		t.Fatal(err)
	}
	hub := ws.NewHub(&lo, nil)
	conv, err := conversation.New(hub, lang, nil, nil, nil, inboxMgr, userMgr, nil, mediaMgr, settings, nil, engine, nil, noWebhooks{}, nil, conversation.Opts{DB: db, Lo: &lo})
	if err != nil {
		t.Fatal(err)
	}
	engine.SetConversationStore(conv)

	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	app := &App{
		ctx:          t.Context(),
		lo:           &lo,
		i18n:         lang,
		inbox:        inboxMgr,
		user:         userMgr,
		setting:      settings,
		conversation: conv,
		db:           db,
		kieapiClient: kieapi.New(&lo),
		kieapiStore:  kieapi.NewStore(db),
	}
	inboxMgr.SetMessageStore(conv)
	inboxMgr.SetUserStore(userMgr)
	if err := app.setting.Update(map[string]any{
		"kieapi.base_url":       server.URL,
		"kieapi.api_key":        "team-secret-key",
		"kieapi.webhook_secret": "whsec_test",
		"app.root_url":          "https://desk.example",
	}); err != nil {
		t.Fatal(err)
	}
	return app, db
}

func sanitizeTestName(name string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '_'
	}, name)
}

func seedKieAPIInbox(t *testing.T, app *App, db *sqlx.DB, channelID string) int {
	t.Helper()
	var inboxID int
	if err := db.Get(&inboxID, `INSERT INTO inboxes (channel, name, "from", config, enabled)
		VALUES ('kieapi_whatsapp', 'Kie WA', '', $1, true) RETURNING id`, `{"channel_id":"`+channelID+`"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := app.kieapiStore.Upsert(kieapi.Account{ChannelID: channelID, Name: "Kie WA", Status: kieapi.StatusConnected}); err != nil {
		t.Fatal(err)
	}
	if err := app.kieapiStore.SetInbox(channelID, inboxID); err != nil {
		t.Fatal(err)
	}
	return inboxID
}

func TestKieAPIWebhookSignatureAndIngest(t *testing.T) {
	downloads := 0
	app, db := newKieAPIApp(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/social/attachments/att_1" {
			downloads++
			w.Header().Set("Content-Type", "text/plain")
			w.Header().Set("Content-Disposition", `attachment; filename="note.txt"`)
			_, _ = w.Write([]byte("file-body"))
			return
		}
		http.NotFound(w, r)
	})
	seedKieAPIInbox(t, app, db, "ch_1")

	textBody := []byte(`{"id":"evt_text","type":"message.received","channel_id":"ch_1","data":{"id":"msg_text","channel_id":"ch_1","direction":"incoming","peer":"+12025550123","peer_name":"Ada Lovelace","text":"hello desk","status":"received"}}`)
	if err := postKieAPIWebhook(app, textBody, "evt_text", kieapi.SignBody(textBody, "whsec_test")); err != nil {
		t.Fatalf("text webhook: %v", err)
	}
	var content string
	if err := db.Get(&content, `SELECT content FROM conversation_messages WHERE source_id = 'msg_text'`); err != nil {
		t.Fatal(err)
	}
	if content != "hello desk" {
		t.Fatalf("unexpected content %q", content)
	}

	if err := postKieAPIWebhook(app, textBody, "evt_text", kieapi.SignBody(textBody, "whsec_test")); err != nil {
		t.Fatalf("duplicate webhook: %v", err)
	}
	var count int
	if err := db.Get(&count, `SELECT COUNT(*) FROM conversation_messages WHERE source_id = 'msg_text'`); err != nil || count != 1 {
		t.Fatalf("dedupe failed count=%d err=%v", count, err)
	}

	if status := postKieAPIWebhookStatus(app, textBody, "evt_bad", "sha256=deadbeef"); status != fasthttp.StatusUnauthorized {
		t.Fatalf("expected invalid signature to return 401, got %d", status)
	}

	attBody := []byte(`{"id":"evt_att","type":"message.received","channel_id":"ch_1","data":{"id":"msg_att","channel_id":"ch_1","direction":"incoming","peer":"+12025550123","attachments":[{"id":"att_1","mime_type":"text/plain","size":9,"filename":"note.txt"}],"status":"received"}}`)
	if err := postKieAPIWebhook(app, attBody, "evt_att", kieapi.SignBody(attBody, "whsec_test")); err != nil {
		t.Fatalf("attachment webhook: %v", err)
	}
	if downloads != 1 {
		t.Fatalf("expected attachment download, got %d", downloads)
	}
	var attCount int
	if err := db.Get(&attCount, `SELECT COUNT(*) FROM media`); err != nil {
		t.Fatal(err)
	}
	if attCount < 1 {
		t.Fatal("expected stored media for inbound attachment")
	}
}

func TestKieAPISyncCreatesInbox(t *testing.T) {
	app, db := newKieAPIApp(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/social/channels" {
			phone := "+15551212"
			_ = json.NewEncoder(w).Encode(kieapi.Page[kieapi.Channel]{Items: []kieapi.Channel{{
				ID: "ch_sync", Platform: "whatsapp", Status: kieapi.StatusConnected, AccountID: &phone,
			}}})
			return
		}
		http.NotFound(w, r)
	})
	accounts, err := syncKieAPIAccounts(app)
	if err != nil {
		t.Fatal(err)
	}
	if len(accounts) != 1 || !accounts[0].InboxID.Valid {
		t.Fatalf("sync did not link inbox: %+v", accounts)
	}
	var channel string
	if err := db.Get(&channel, `SELECT channel FROM inboxes WHERE id = $1`, accounts[0].InboxID.Int); err != nil {
		t.Fatal(err)
	}
	if channel != "kieapi_whatsapp" {
		t.Fatalf("unexpected inbox channel %s", channel)
	}
	if accounts[0].MaskedPhone == "" || accounts[0].MaskedPhone == "+15551212" || accounts[0].MaskedPhone == "15551212" {
		t.Fatalf("phone was not masked: %q", accounts[0].MaskedPhone)
	}
}

func TestKieAPISettingsNeverEchoSecrets(t *testing.T) {
	app, _ := newKieAPIApp(t, func(http.ResponseWriter, *http.Request) {})
	req := &fastglue.Request{RequestCtx: &fasthttp.RequestCtx{}, Context: app}
	if err := handleGetKieAPISettings(req); err != nil {
		t.Fatal(err)
	}
	body := string(req.RequestCtx.Response.Body())
	if strings.Contains(body, "team-secret-key") || strings.Contains(body, "whsec_test") {
		t.Fatalf("settings response leaked a secret: %s", body)
	}
}

func newKieAPIRequestForTest(app *App, payload any, channelID string) *fastglue.Request {
	ctx := &fasthttp.RequestCtx{}
	ctx.Init(&fasthttp.Request{}, nil, nil)
	ctx.Request.Header.SetMethod(http.MethodPost)
	ctx.Request.Header.SetContentType("application/json")
	if payload != nil {
		raw, _ := json.Marshal(payload)
		ctx.Request.SetBody(raw)
	}
	if channelID != "" {
		ctx.SetUserValue("channel_id", channelID)
	}
	return &fastglue.Request{RequestCtx: ctx, Context: app}
}

func TestKieAPIProtocolCreate(t *testing.T) {
	bodies := make(chan kieapi.CreateChannelRequest, 1)
	app, db := newKieAPIApp(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/social/channels" {
			http.NotFound(w, r)
			return
		}
		var body kieapi.CreateChannelRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode create body: %v", err)
		}
		bodies <- body
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(kieapi.Channel{
			ID: "ch_protocol", Platform: kieapi.PlatformWhatsApp,
			Status: kieapi.StatusPending, Login: &kieapi.Login{Type: "waiting"},
		})
	})
	session := "15551234567,noise-pub,noise-priv,identity-pub,identity-priv,identity-id"
	req := newKieAPIRequestForTest(app, map[string]any{
		"name":    "Protocol line",
		"login":   kieapi.LoginProtocol,
		"session": session,
		"proxy": map[string]any{
			"protocol": "http", "host": "proxy.example", "port": 8080,
		},
	}, "")
	if err := handleCreateKieAPIAccount(req); err != nil {
		t.Fatal(err)
	}
	if status := req.RequestCtx.Response.StatusCode(); status != fasthttp.StatusOK {
		t.Fatalf("create protocol account: status %d: %s", status, req.RequestCtx.Response.Body())
	}
	body := <-bodies
	if body.Login != kieapi.LoginProtocol || body.Fields["session"] != session {
		t.Fatalf("create request did not send protocol session: %+v", body)
	}
	var method string
	if err := db.Get(&method, `SELECT login_method FROM kieapi_whatsapp_accounts WHERE channel_id = 'ch_protocol'`); err != nil {
		t.Fatal(err)
	}
	if method != kieapi.LoginProtocol {
		t.Fatalf("login_method = %q, want protocol", method)
	}
}

func TestKieAPIProtocolRequiresSession(t *testing.T) {
	called := make(chan struct{}, 1)
	app, _ := newKieAPIApp(t, func(w http.ResponseWriter, r *http.Request) {
		called <- struct{}{}
		http.Error(w, "unexpected upstream call", http.StatusInternalServerError)
	})
	req := newKieAPIRequestForTest(app, map[string]any{
		"login": "protocol",
		"proxy": map[string]any{"protocol": "http", "host": "proxy.example", "port": 8080},
	}, "")
	_ = handleCreateKieAPIAccount(req)
	if status := req.RequestCtx.Response.StatusCode(); status != fasthttp.StatusBadRequest {
		t.Fatalf("expected 400 without a session, got %d: %s", status, req.RequestCtx.Response.Body())
	}
	select {
	case <-called:
		t.Fatal("expected no upstream call")
	default:
	}
}

func TestKieAPIProtocolReloginAndLoginStep(t *testing.T) {
	relogins := make(chan kieapi.ReloginRequest, 3)
	logins := make(chan kieapi.SubmitLoginRequest, 2)
	app, db := newKieAPIApp(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/relogin"):
			var body kieapi.ReloginRequest
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode relogin body: %v", err)
			}
			relogins <- body
			_ = json.NewEncoder(w).Encode(kieapi.Channel{
				ID: "ch_proto", Platform: kieapi.PlatformWhatsApp, Status: kieapi.StatusPending,
				Login: &kieapi.Login{Type: "input", Fields: []kieapi.LoginField{{
					ID: "session", Name: "Primary device session", Type: "password",
				}}},
			})
		case strings.HasSuffix(r.URL.Path, "/login"):
			var body kieapi.SubmitLoginRequest
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode login body: %v", err)
			}
			logins <- body
			_ = json.NewEncoder(w).Encode(kieapi.Channel{
				ID: "ch_proto", Platform: kieapi.PlatformWhatsApp, Status: kieapi.StatusConnected,
				Login: nil,
			})
		default:
			http.NotFound(w, r)
		}
	})
	if _, err := app.kieapiStore.Upsert(kieapi.Account{
		ChannelID: "ch_proto", Name: "Protocol line", Status: kieapi.StatusLoginRequired,
	}); err != nil {
		t.Fatal(err)
	}

	// A channel synced from KieAPI has no local login_method. Omitting login lets
	// KieAPI reuse the method it used last, then the input step teaches us it.
	req := newKieAPIRequestForTest(app, map[string]any{}, "ch_proto")
	if err := handleReloginKieAPIAccount(req); err != nil {
		t.Fatal(err)
	}
	if status := req.RequestCtx.Response.StatusCode(); status != fasthttp.StatusOK {
		t.Fatalf("relogin: status %d: %s", status, req.RequestCtx.Response.Body())
	}
	if body := <-relogins; body.Login != "" || len(body.Fields) != 0 {
		t.Fatalf("unknown login method should be omitted, got %+v", body)
	}
	var method string
	if err := db.Get(&method, `SELECT login_method FROM kieapi_whatsapp_accounts WHERE channel_id = 'ch_proto'`); err != nil {
		t.Fatal(err)
	}
	if method != kieapi.LoginProtocol {
		t.Fatalf("login_method = %q, want protocol from the input step", method)
	}

	session := "15551234567,noise-pub,noise-priv,identity-pub,identity-priv,identity-id"
	req = newKieAPIRequestForTest(app, map[string]any{
		"fields": map[string]string{"session": session},
	}, "ch_proto")
	if err := handleSubmitKieAPIAccountLogin(req); err != nil {
		t.Fatal(err)
	}
	if status := req.RequestCtx.Response.StatusCode(); status != fasthttp.StatusOK {
		t.Fatalf("submit login: status %d: %s", status, req.RequestCtx.Response.Body())
	}
	if body := <-logins; body.Fields["session"] != session {
		t.Fatalf("submit login did not send the session: %+v", body)
	}

	// Reconnect now uses the stored protocol method and reuses KieAPI's saved
	// encrypted session by omitting fields.
	req = newKieAPIRequestForTest(app, map[string]any{}, "ch_proto")
	if err := handleReloginKieAPIAccount(req); err != nil {
		t.Fatal(err)
	}
	if status := req.RequestCtx.Response.StatusCode(); status != fasthttp.StatusOK {
		t.Fatalf("protocol relogin: status %d: %s", status, req.RequestCtx.Response.Body())
	}
	if body := <-relogins; body.Login != kieapi.LoginProtocol || len(body.Fields) != 0 {
		t.Fatalf("protocol relogin should reuse the saved session, got %+v", body)
	}

	// A reconnect may also replace the saved session with a new value.
	req = newKieAPIRequestForTest(app, map[string]any{
		"login": "protocol", "session": session,
	}, "ch_proto")
	if err := handleReloginKieAPIAccount(req); err != nil {
		t.Fatal(err)
	}
	if body := <-relogins; body.Login != kieapi.LoginProtocol || body.Fields["session"] != session {
		t.Fatalf("protocol relogin did not carry the new session: %+v", body)
	}
}

func postKieAPIWebhook(app *App, body []byte, eventID, signature string) error {
	ctx := &fasthttp.RequestCtx{}
	ctx.Request.Header.SetMethod(http.MethodPost)
	ctx.Request.SetBody(body)
	ctx.Request.Header.Set(kieapi.SignatureHeader, signature)
	ctx.Request.Header.Set(kieapi.EventIDHeader, eventID)
	if err := handleKieAPIWebhook(&fastglue.Request{RequestCtx: ctx, Context: app}); err != nil {
		return err
	}
	if ctx.Response.StatusCode() >= 300 {
		return &webhookStatusError{status: ctx.Response.StatusCode(), body: string(ctx.Response.Body())}
	}
	return nil
}

func postKieAPIWebhookStatus(app *App, body []byte, eventID, signature string) int {
	ctx := &fasthttp.RequestCtx{}
	ctx.Request.Header.SetMethod(http.MethodPost)
	ctx.Request.SetBody(body)
	ctx.Request.Header.Set(kieapi.SignatureHeader, signature)
	ctx.Request.Header.Set(kieapi.EventIDHeader, eventID)
	_ = handleKieAPIWebhook(&fastglue.Request{RequestCtx: ctx, Context: app})
	return ctx.Response.StatusCode()
}

type webhookStatusError struct {
	status int
	body   string
}

func (e *webhookStatusError) Error() string {
	return e.body
}
