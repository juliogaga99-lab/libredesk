package main

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/abhinavxd/libredesk/internal/envelope"
	"github.com/abhinavxd/libredesk/internal/inbox"
	imodels "github.com/abhinavxd/libredesk/internal/inbox/models"
	"github.com/abhinavxd/libredesk/internal/kieapi"
	"github.com/abhinavxd/libredesk/internal/stringutil"
	"github.com/google/uuid"
	"github.com/valyala/fasthttp"
	"github.com/volatiletech/null/v9"
	"github.com/zerodha/fastglue"
)

const kieapiWebhookPath = "/webhooks/kieapi"

type kieapiSettingsResponse struct {
	BaseURL          string `json:"base_url"`
	APIKey           string `json:"api_key"`
	APIKeySet        bool   `json:"api_key_set"`
	WebhookSecret    string `json:"webhook_secret"`
	WebhookSecretSet bool   `json:"webhook_secret_set"`
	WebhookURL       string `json:"webhook_url"`
}

type kieapiSettingsRequest struct {
	BaseURL       string `json:"base_url"`
	APIKey        string `json:"api_key"`
	WebhookSecret string `json:"webhook_secret"`
}

type kieapiCreateAccountRequest struct {
	Name        string `json:"name"`
	Login       string `json:"login"`
	PhoneNumber string `json:"phone_number"`
	Session     string `json:"session"`
	Proxy       struct {
		Protocol string `json:"protocol"`
		Host     string `json:"host"`
		Port     int    `json:"port"`
		Username string `json:"username"`
		Password string `json:"password"`
	} `json:"proxy"`
}

type kieapiReloginRequest struct {
	Login       string `json:"login"`
	PhoneNumber string `json:"phone_number"`
	Session     string `json:"session"`
}

type kieapiSubmitLoginRequest struct {
	Fields map[string]string `json:"fields"`
}

func isKieAPILoginMethod(login string) bool {
	return login == kieapi.LoginQR || login == kieapi.LoginPhone || login == kieapi.LoginProtocol
}

func (app *App) KieAPIConfig() (kieapi.Config, error) {
	base, err := settingString(app, "kieapi.base_url")
	if err != nil {
		return kieapi.Config{}, err
	}
	key, err := settingString(app, "kieapi.api_key")
	if err != nil {
		return kieapi.Config{}, err
	}
	secret, err := settingString(app, "kieapi.webhook_secret")
	if err != nil {
		return kieapi.Config{}, err
	}
	if strings.TrimSpace(base) == "" {
		base = "https://kieapi.com"
	}
	return kieapi.Config{BaseURL: base, APIKey: key, WebhookSecret: secret}, nil
}

func settingString(app *App, key string) (string, error) {
	raw, err := app.setting.Get(key)
	if err != nil {
		return "", err
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return strings.Trim(string(raw), `"`), nil
	}
	return value, nil
}

func maskedSecret(value string) string {
	if value == "" {
		return ""
	}
	return strings.Repeat(stringutil.PasswordDummy, 10)
}

func isMaskedSecret(value string) bool {
	return value == "" || strings.Contains(value, stringutil.PasswordDummy)
}

func kieapiWebhookURL(app *App) string {
	root, err := app.setting.GetAppRootURL()
	if err != nil {
		return kieapiWebhookPath
	}
	return strings.TrimRight(root, "/") + kieapiWebhookPath
}

func handleGetKieAPISettings(r *fastglue.Request) error {
	app := r.Context.(*App)
	cfg, err := app.KieAPIConfig()
	if err != nil {
		return sendErrorEnvelope(r, err)
	}
	return r.SendEnvelope(kieapiSettingsResponse{
		BaseURL:          cfg.BaseURL,
		APIKey:           maskedSecret(cfg.APIKey),
		APIKeySet:        cfg.APIKey != "",
		WebhookSecret:    maskedSecret(cfg.WebhookSecret),
		WebhookSecretSet: cfg.WebhookSecret != "",
		WebhookURL:       kieapiWebhookURL(app),
	})
}

func handleUpdateKieAPISettings(r *fastglue.Request) error {
	app := r.Context.(*App)
	var req kieapiSettingsRequest
	if err := r.Decode(&req, "json"); err != nil {
		return r.SendErrorEnvelope(fasthttp.StatusBadRequest, app.i18n.T("globals.messages.badRequest"), nil, envelope.InputError)
	}
	current, err := app.KieAPIConfig()
	if err != nil {
		return sendErrorEnvelope(r, err)
	}
	base := strings.TrimSpace(req.BaseURL)
	if base == "" {
		base = current.BaseURL
	}
	apiKey := current.APIKey
	if !isMaskedSecret(req.APIKey) {
		apiKey = strings.TrimSpace(req.APIKey)
	}
	secret := current.WebhookSecret
	if !isMaskedSecret(req.WebhookSecret) {
		secret = strings.TrimSpace(req.WebhookSecret)
	}
	if err := app.setting.Update(map[string]any{
		"kieapi.base_url":       base,
		"kieapi.api_key":        apiKey,
		"kieapi.webhook_secret": secret,
	}); err != nil {
		return sendErrorEnvelope(r, err)
	}
	return handleGetKieAPISettings(r)
}

func handleRegisterKieAPIWebhook(r *fastglue.Request) error {
	app := r.Context.(*App)
	cfg, err := app.KieAPIConfig()
	if err != nil {
		return sendErrorEnvelope(r, err)
	}
	if !cfg.Ready() {
		return r.SendErrorEnvelope(fasthttp.StatusBadRequest, app.i18n.T("admin.kieapi.error.notConfigured"), nil, envelope.InputError)
	}
	callback := kieapiWebhookURL(app)
	ctx, cancel := context.WithTimeout(r.RequestCtx, 30*time.Second)
	defer cancel()
	updated, err := app.kieapiClient.SetWebhook(ctx, cfg, callback)
	if err != nil {
		app.lo.Error("error registering kieapi webhook", "error", err)
		return r.SendErrorEnvelope(fasthttp.StatusBadGateway, err.Error(), nil, envelope.GeneralError)
	}
	if updated.SigningSecret != nil && *updated.SigningSecret != "" {
		if err := app.setting.Update(map[string]any{"kieapi.webhook_secret": *updated.SigningSecret}); err != nil {
			return sendErrorEnvelope(r, err)
		}
	}
	return handleGetKieAPISettings(r)
}

func handleListKieAPIAccounts(r *fastglue.Request) error {
	app := r.Context.(*App)
	accounts, err := app.kieapiStore.List()
	if err != nil {
		app.lo.Error("error listing kieapi accounts", "error", err)
		return sendErrorEnvelope(r, envelope.NewError(envelope.GeneralError, app.i18n.T("globals.messages.somethingWentWrong"), nil))
	}
	cfg, _ := app.KieAPIConfig()
	if cfg.Ready() && app.kieapiClient != nil {
		ctx, cancel := context.WithTimeout(r.RequestCtx, 20*time.Second)
		defer cancel()
		if remote, err := app.kieapiClient.ListWhatsAppChannels(ctx, cfg); err == nil {
			byID := map[string]kieapi.Channel{}
			for _, ch := range remote {
				byID[ch.ID] = ch
			}
			for i := range accounts {
				if ch, ok := byID[accounts[i].ChannelID]; ok {
					accounts[i] = mergeAccountChannel(accounts[i], ch)
					_ = app.kieapiStore.UpdateStatus(ch.ID, ch.Status, kieapi.LoginErrorText(ch), kieapi.PhoneFromChannel(ch), kieapi.PhoneFromChannel(ch))
					if ch.Status == kieapi.StatusConnected {
						if linked, err := ensureKieAPIInbox(app, accounts[i], ch); err == nil {
							accounts[i] = linked
						}
					}
				}
			}
		}
	}
	if accounts == nil {
		accounts = []kieapi.Account{}
	}
	return r.SendEnvelope(accounts)
}

func handleCreateKieAPIAccount(r *fastglue.Request) error {
	app := r.Context.(*App)
	var req kieapiCreateAccountRequest
	if err := r.Decode(&req, "json"); err != nil {
		return r.SendErrorEnvelope(fasthttp.StatusBadRequest, app.i18n.T("globals.messages.badRequest"), nil, envelope.InputError)
	}
	login := strings.ToLower(strings.TrimSpace(req.Login))
	if login == "" {
		login = kieapi.LoginQR
	}
	if !isKieAPILoginMethod(login) {
		return r.SendErrorEnvelope(fasthttp.StatusBadRequest, app.i18n.T("admin.kieapi.error.loginMethod"), nil, envelope.InputError)
	}
	if login == kieapi.LoginPhone && strings.TrimSpace(req.PhoneNumber) == "" {
		return r.SendErrorEnvelope(fasthttp.StatusBadRequest, app.i18n.T("admin.kieapi.error.phoneRequired"), nil, envelope.InputError)
	}
	if login == kieapi.LoginProtocol && strings.TrimSpace(req.Session) == "" {
		return r.SendErrorEnvelope(fasthttp.StatusBadRequest, app.i18n.T("admin.kieapi.error.sessionRequired"), nil, envelope.InputError)
	}
	if err := validateKieAPIProxy(app, req.Proxy.Protocol, req.Proxy.Host, req.Proxy.Port); err != nil {
		return sendErrorEnvelope(r, err)
	}
	cfg, err := app.KieAPIConfig()
	if err != nil {
		return sendErrorEnvelope(r, err)
	}
	if !cfg.Ready() {
		return r.SendErrorEnvelope(fasthttp.StatusBadRequest, app.i18n.T("admin.kieapi.error.notConfigured"), nil, envelope.InputError)
	}

	create := kieapi.CreateChannelRequest{
		Platform: kieapi.PlatformWhatsApp,
		Login:    login,
		Proxy: kieapi.Proxy{
			Protocol: strings.ToLower(req.Proxy.Protocol),
			Host:     strings.TrimSpace(req.Proxy.Host),
			Port:     req.Proxy.Port,
			Username: strings.TrimSpace(req.Proxy.Username),
			Password: req.Proxy.Password,
		},
	}
	if login == kieapi.LoginPhone {
		create.Fields = map[string]string{"phone_number": strings.TrimSpace(req.PhoneNumber)}
	}
	if login == kieapi.LoginProtocol {
		create.Fields = map[string]string{"session": strings.TrimSpace(req.Session)}
	}

	ctx, cancel := context.WithTimeout(r.RequestCtx, 30*time.Second)
	defer cancel()
	ch, err := app.kieapiClient.CreateChannel(ctx, cfg, create, uuid.NewString())
	if err != nil {
		app.lo.Error("error creating kieapi channel", "error", err)
		return r.SendErrorEnvelope(fasthttp.StatusBadGateway, err.Error(), nil, envelope.GeneralError)
	}

	acc := kieapi.AccountFromChannel(ch, strings.TrimSpace(req.Name), login)
	if req.PhoneNumber != "" && acc.PhoneNumber == "" {
		acc.PhoneNumber = kieapi.NormalizePeer(req.PhoneNumber)
		acc.AccountID = acc.PhoneNumber
	}
	acc.ProxyProtocol = create.Proxy.Protocol
	acc.ProxyHost = create.Proxy.Host
	acc.ProxyPort = create.Proxy.Port
	acc.ProxyUsername = create.Proxy.Username
	saved, err := app.kieapiStore.Upsert(acc)
	if err != nil {
		app.lo.Error("error saving kieapi account", "error", err)
		return sendErrorEnvelope(r, envelope.NewError(envelope.GeneralError, app.i18n.T("globals.messages.somethingWentWrong"), nil))
	}
	saved.Login = ch.Login
	if ch.Status == kieapi.StatusConnected {
		if linked, err := ensureKieAPIInbox(app, saved, ch); err == nil {
			saved = linked
		}
	}
	return r.SendEnvelope(saved)
}

func handleGetKieAPIAccount(r *fastglue.Request) error {
	app := r.Context.(*App)
	channelID := r.RequestCtx.UserValue("channel_id").(string)
	acc, err := refreshKieAPIAccount(app, channelID)
	if err != nil {
		return sendErrorEnvelope(r, err)
	}
	return r.SendEnvelope(acc)
}

func handleReloginKieAPIAccount(r *fastglue.Request) error {
	app := r.Context.(*App)
	channelID := r.RequestCtx.UserValue("channel_id").(string)
	var req kieapiReloginRequest
	_ = r.Decode(&req, "json")
	login := strings.ToLower(strings.TrimSpace(req.Login))
	acc, err := app.kieapiStore.GetByChannelID(channelID)
	if err != nil {
		return r.SendErrorEnvelope(fasthttp.StatusNotFound, app.i18n.T("admin.kieapi.error.accountNotFound"), nil, envelope.NotFoundError)
	}
	if login == "" {
		login = acc.LoginMethod
	}
	if login != "" && !isKieAPILoginMethod(login) {
		return r.SendErrorEnvelope(fasthttp.StatusBadRequest, app.i18n.T("admin.kieapi.error.loginMethod"), nil, envelope.InputError)
	}
	cfg, err := app.KieAPIConfig()
	if err != nil {
		return sendErrorEnvelope(r, err)
	}
	relogin := kieapi.ReloginRequest{Login: login}
	if login == kieapi.LoginPhone {
		phone := strings.TrimSpace(req.PhoneNumber)
		if phone == "" {
			phone = acc.PhoneNumber
		}
		if phone == "" {
			return r.SendErrorEnvelope(fasthttp.StatusBadRequest, app.i18n.T("admin.kieapi.error.phoneRequired"), nil, envelope.InputError)
		}
		relogin.Fields = map[string]string{"phone_number": phone}
	}
	if login == kieapi.LoginProtocol {
		if session := strings.TrimSpace(req.Session); session != "" {
			relogin.Fields = map[string]string{"session": session}
		}
	}
	ctx, cancel := context.WithTimeout(r.RequestCtx, 30*time.Second)
	defer cancel()
	ch, err := app.kieapiClient.Relogin(ctx, cfg, channelID, relogin)
	if err != nil {
		return r.SendErrorEnvelope(fasthttp.StatusBadGateway, err.Error(), nil, envelope.GeneralError)
	}
	updated := mergeAccountChannel(acc, ch)
	if login != "" {
		updated.LoginMethod = login
	}
	saved, err := app.kieapiStore.Upsert(updated)
	if err != nil {
		return sendErrorEnvelope(r, envelope.NewError(envelope.GeneralError, app.i18n.T("globals.messages.somethingWentWrong"), nil))
	}
	saved.Login = ch.Login
	return r.SendEnvelope(saved)
}

func handleSubmitKieAPIAccountLogin(r *fastglue.Request) error {
	app := r.Context.(*App)
	channelID := r.RequestCtx.UserValue("channel_id").(string)
	var req kieapiSubmitLoginRequest
	if err := r.Decode(&req, "json"); err != nil {
		return r.SendErrorEnvelope(fasthttp.StatusBadRequest, app.i18n.T("globals.messages.badRequest"), nil, envelope.InputError)
	}
	fields := make(map[string]string, len(req.Fields))
	for id, value := range req.Fields {
		id = strings.TrimSpace(id)
		if id == "" || strings.TrimSpace(value) == "" {
			return r.SendErrorEnvelope(fasthttp.StatusBadRequest, app.i18n.T("admin.kieapi.error.loginFieldsRequired"), nil, envelope.InputError)
		}
		if id == "session" {
			value = strings.TrimSpace(value)
		}
		fields[id] = value
	}
	if len(fields) == 0 {
		return r.SendErrorEnvelope(fasthttp.StatusBadRequest, app.i18n.T("admin.kieapi.error.loginFieldsRequired"), nil, envelope.InputError)
	}
	acc, err := app.kieapiStore.GetByChannelID(channelID)
	if err != nil {
		return r.SendErrorEnvelope(fasthttp.StatusNotFound, app.i18n.T("admin.kieapi.error.accountNotFound"), nil, envelope.NotFoundError)
	}
	cfg, err := app.KieAPIConfig()
	if err != nil {
		return sendErrorEnvelope(r, err)
	}
	if !cfg.Ready() {
		return r.SendErrorEnvelope(fasthttp.StatusBadRequest, app.i18n.T("admin.kieapi.error.notConfigured"), nil, envelope.InputError)
	}
	ctx, cancel := context.WithTimeout(r.RequestCtx, 30*time.Second)
	defer cancel()
	ch, err := app.kieapiClient.SubmitLogin(ctx, cfg, channelID, fields)
	if err != nil {
		return r.SendErrorEnvelope(fasthttp.StatusBadGateway, err.Error(), nil, envelope.GeneralError)
	}
	updated := mergeAccountChannel(acc, ch)
	if updated.LoginMethod == "" {
		if _, ok := fields["session"]; ok {
			updated.LoginMethod = kieapi.LoginProtocol
		} else {
			updated.LoginMethod = inferKieAPILoginMethod(ch.Login)
		}
	}
	saved, err := app.kieapiStore.Upsert(updated)
	if err != nil {
		return sendErrorEnvelope(r, envelope.NewError(envelope.GeneralError, app.i18n.T("globals.messages.somethingWentWrong"), nil))
	}
	saved.Login = ch.Login
	if ch.Status == kieapi.StatusConnected {
		if linked, err := ensureKieAPIInbox(app, saved, ch); err == nil {
			linked.Login = ch.Login
			saved = linked
		}
	}
	return r.SendEnvelope(saved)
}

func handleDeleteKieAPIAccount(r *fastglue.Request) error {
	app := r.Context.(*App)
	channelID := r.RequestCtx.UserValue("channel_id").(string)
	acc, err := app.kieapiStore.GetByChannelID(channelID)
	if err != nil {
		return r.SendErrorEnvelope(fasthttp.StatusNotFound, app.i18n.T("admin.kieapi.error.accountNotFound"), nil, envelope.NotFoundError)
	}
	cfg, err := app.KieAPIConfig()
	if err != nil {
		return sendErrorEnvelope(r, err)
	}
	if cfg.Ready() {
		ctx, cancel := context.WithTimeout(r.RequestCtx, 30*time.Second)
		defer cancel()
		if _, err := app.kieapiClient.Disconnect(ctx, cfg, channelID); err != nil {
			app.lo.Warn("error disconnecting kieapi channel", "channel_id", channelID, "error", err)
		}
	}
	if acc.InboxID.Valid {
		if rec, err := app.inbox.GetDBRecord(acc.InboxID.Int); err == nil && rec.Enabled {
			if _, err := app.inbox.Toggle(r.RequestCtx, rec.ID); err != nil {
				app.lo.Error("error disabling kieapi inbox", "inbox_id", rec.ID, "error", err)
			}
		}
	}
	if err := app.kieapiStore.Delete(channelID); err != nil {
		return sendErrorEnvelope(r, envelope.NewError(envelope.GeneralError, app.i18n.T("globals.messages.somethingWentWrong"), nil))
	}
	return r.SendEnvelope(true)
}

func handleSyncKieAPIAccounts(r *fastglue.Request) error {
	app := r.Context.(*App)
	linked, err := syncKieAPIAccounts(app)
	if err != nil {
		return sendErrorEnvelope(r, err)
	}
	return r.SendEnvelope(map[string]any{"accounts": linked})
}

func syncKieAPIAccounts(app *App) ([]kieapi.Account, error) {
	cfg, err := app.KieAPIConfig()
	if err != nil {
		return nil, err
	}
	if !cfg.Ready() {
		return nil, envelope.NewError(envelope.InputError, app.i18n.T("admin.kieapi.error.notConfigured"), nil)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	channels, err := app.kieapiClient.ListWhatsAppChannels(ctx, cfg)
	if err != nil {
		return nil, envelope.NewError(envelope.GeneralError, err.Error(), nil)
	}
	out := make([]kieapi.Account, 0, len(channels))
	for _, ch := range channels {
		if ch.Platform != "" && ch.Platform != kieapi.PlatformWhatsApp {
			continue
		}
		acc := kieapi.AccountFromChannel(ch, "", "")
		if existing, err := app.kieapiStore.GetByChannelID(ch.ID); err == nil {
			acc.InboxID = existing.InboxID
			if existing.Name != "" {
				acc.Name = existing.Name
			}
			acc.LoginMethod = existing.LoginMethod
		}
		if acc.LoginMethod == "" {
			acc.LoginMethod = inferKieAPILoginMethod(ch.Login)
		}
		saved, err := app.kieapiStore.Upsert(acc)
		if err != nil {
			return nil, err
		}
		if ch.Status == kieapi.StatusConnected {
			if linked, err := ensureKieAPIInbox(app, saved, ch); err == nil {
				saved = linked
			} else {
				app.lo.Error("error linking kieapi inbox", "channel_id", ch.ID, "error", err)
			}
		}
		out = append(out, saved)
	}
	return out, nil
}

func refreshKieAPIAccount(app *App, channelID string) (kieapi.Account, error) {
	acc, err := app.kieapiStore.GetByChannelID(channelID)
	if err != nil {
		return kieapi.Account{}, envelope.NewError(envelope.NotFoundError, app.i18n.T("admin.kieapi.error.accountNotFound"), nil)
	}
	cfg, err := app.KieAPIConfig()
	if err != nil {
		return acc, err
	}
	if !cfg.Ready() {
		return acc, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ch, err := app.kieapiClient.GetChannel(ctx, cfg, channelID)
	if err != nil {
		return acc, envelope.NewError(envelope.GeneralError, err.Error(), nil)
	}
	updated := mergeAccountChannel(acc, ch)
	saved, err := app.kieapiStore.Upsert(updated)
	if err != nil {
		return acc, err
	}
	saved.Login = ch.Login
	if ch.Status == kieapi.StatusConnected {
		if linked, err := ensureKieAPIInbox(app, saved, ch); err == nil {
			linked.Login = ch.Login
			return linked, nil
		}
	}
	return saved, nil
}

func mergeAccountChannel(acc kieapi.Account, ch kieapi.Channel) kieapi.Account {
	fresh := kieapi.AccountFromChannel(ch, acc.Name, acc.LoginMethod)
	fresh.ID = acc.ID
	fresh.InboxID = acc.InboxID
	fresh.InboxName = acc.InboxName
	fresh.CreatedAt = acc.CreatedAt
	if acc.ProxyHost != "" && fresh.ProxyHost == "" {
		fresh.ProxyProtocol = acc.ProxyProtocol
		fresh.ProxyHost = acc.ProxyHost
		fresh.ProxyPort = acc.ProxyPort
		fresh.ProxyUsername = acc.ProxyUsername
	}
	if acc.PhoneNumber != "" && fresh.PhoneNumber == "" {
		fresh.PhoneNumber = acc.PhoneNumber
		fresh.AccountID = acc.AccountID
	}
	if fresh.LoginMethod == "" {
		fresh.LoginMethod = inferKieAPILoginMethod(ch.Login)
	}
	fresh.Login = ch.Login
	return fresh
}

func inferKieAPILoginMethod(login *kieapi.Login) string {
	if login == nil {
		return ""
	}
	if login.Type == kieapi.LoginQR {
		return kieapi.LoginQR
	}
	if login.Type != "input" {
		return ""
	}
	for _, field := range login.Fields {
		switch field.ID {
		case "session":
			return kieapi.LoginProtocol
		case "phone_number":
			return kieapi.LoginPhone
		}
	}
	return ""
}

func ensureKieAPIInbox(app *App, acc kieapi.Account, ch kieapi.Channel) (kieapi.Account, error) {
	if acc.InboxID.Valid {
		return acc, nil
	}
	name := acc.Name
	if name == "" {
		name = kieapi.NameFromChannel(ch, "")
	}
	created, err := app.inbox.Create(imodels.Inbox{
		Channel: inbox.ChannelKieAPIWhatsApp,
		Name:    name,
		Enabled: true,
		Config:  kieapi.InboxConfigJSON(ch.ID, kieapi.PhoneFromChannel(ch)),
	})
	if err != nil {
		return acc, err
	}
	if err := app.kieapiStore.SetInbox(ch.ID, created.ID); err != nil {
		return acc, err
	}
	if err := reloadInbox(app, created.ID); err != nil {
		app.lo.Error("error loading kieapi inbox", "inbox_id", created.ID, "error", err)
	}
	acc.InboxID = null.IntFrom(created.ID)
	acc.InboxName = null.StringFrom(created.Name)
	return acc, nil
}

func validateKieAPIProxy(app *App, protocol, host string, port int) error {
	protocol = strings.ToLower(strings.TrimSpace(protocol))
	if protocol != "socks5" && protocol != "http" {
		return envelope.NewError(envelope.InputError, app.i18n.T("admin.kieapi.error.proxyProtocol"), nil)
	}
	if strings.TrimSpace(host) == "" || port <= 0 || port > 65535 {
		return envelope.NewError(envelope.InputError, app.i18n.T("admin.kieapi.error.proxyHostPort"), nil)
	}
	return nil
}
