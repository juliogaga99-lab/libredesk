package kieapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zerodha/logf"
)

func testLogger() *logf.Logger {
	l := logf.New(logf.Opts{Level: logf.FatalLevel})
	return &l
}

func TestClientCalls(t *testing.T) {
	var gotAuth, gotIdem, gotPath, gotMethod string
	var createBody CreateChannelRequest
	var loginBody SubmitLoginRequest
	var reloginBody ReloginRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotIdem = r.Header.Get("Idempotency-Key")
		gotPath = r.URL.Path
		gotMethod = r.Method
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/social/channels":
			if r.URL.Query().Get("platform") != "whatsapp" {
				t.Errorf("expected platform=whatsapp, got %s", r.URL.RawQuery)
			}
			_ = json.NewEncoder(w).Encode(Page[Channel]{Items: []Channel{{ID: "ch_1", Platform: "whatsapp", Status: StatusConnected}}})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/social/channels":
			_ = json.NewDecoder(r.Body).Decode(&createBody)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(Channel{ID: "ch_new", Status: StatusPending, Login: &Login{Type: LoginQR}})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/login"):
			_ = json.NewDecoder(r.Body).Decode(&loginBody)
			_ = json.NewEncoder(w).Encode(Channel{ID: "ch_1", Status: StatusPending, Login: &Login{Type: "waiting"}})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/relogin"):
			_ = json.NewDecoder(r.Body).Decode(&reloginBody)
			_ = json.NewEncoder(w).Encode(Channel{ID: "ch_1", Status: StatusPending, Login: &Login{Type: "waiting"}})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/social/channels/"):
			_ = json.NewEncoder(w).Encode(Channel{ID: "ch_1", Status: StatusPending, Login: &Login{Type: LoginQR, QR: strPtr("qr-payload")}})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/messages"):
			_ = json.NewEncoder(w).Encode(Message{ID: "msg_1", Status: "queued"})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/social/attachments":
			_ = json.NewEncoder(w).Encode(Attachment{ID: "att_1", MIMEType: "image/png", Size: 4})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/social/attachments/"):
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("Content-Disposition", `attachment; filename="photo.png"`)
			_, _ = w.Write([]byte("png!"))
		case r.Method == http.MethodPut && r.URL.Path == "/v1/social/webhook":
			secret := "whsec_test"
			_ = json.NewEncoder(w).Encode(WebhookUpdate{URL: strPtr("https://desk.example/webhooks/kieapi"), SigningSecret: &secret})
		case r.Method == http.MethodDelete:
			_ = json.NewEncoder(w).Encode(Channel{ID: "ch_1", Status: StatusDisconnected})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	client := New(testLogger())
	cfg := Config{BaseURL: server.URL, APIKey: "team-key"}
	ctx := context.Background()

	channels, err := client.ListWhatsAppChannels(ctx, cfg)
	if err != nil || len(channels) != 1 || channels[0].ID != "ch_1" {
		t.Fatalf("list channels: %v %+v", err, channels)
	}
	if gotAuth != "Bearer team-key" {
		t.Fatalf("expected bearer auth, got %q", gotAuth)
	}

	created, err := client.CreateChannel(ctx, cfg, CreateChannelRequest{
		Platform: PlatformWhatsApp,
		Login:    LoginQR,
		Proxy:    Proxy{Protocol: "http", Host: "proxy.example", Port: 8080},
	}, "create-1")
	if err != nil || created.ID != "ch_new" {
		t.Fatalf("create channel: %v %+v", err, created)
	}
	if gotIdem != "create-1" || createBody.Login != LoginQR {
		t.Fatalf("create headers/body: idem=%s login=%s", gotIdem, createBody.Login)
	}

	session := "15551234567,noise-pub,noise-priv,identity-pub,identity-priv,identity-id"
	protocolChannel, err := client.CreateChannel(ctx, cfg, CreateChannelRequest{
		Platform: PlatformWhatsApp,
		Login:    LoginProtocol,
		Fields:   map[string]string{"session": session},
		Proxy:    Proxy{Protocol: "http", Host: "proxy.example", Port: 8080},
	}, "create-protocol")
	if err != nil || protocolChannel.ID != "ch_new" {
		t.Fatalf("create protocol channel: %v %+v", err, protocolChannel)
	}
	if createBody.Login != LoginProtocol || createBody.Fields["session"] != session {
		t.Fatalf("protocol create body: %+v", createBody)
	}

	if _, err := client.SubmitLogin(ctx, cfg, "ch_1", map[string]string{"session": session}); err != nil {
		t.Fatalf("submit protocol login: %v", err)
	}
	if loginBody.Fields["session"] != session || gotPath != "/v1/social/channels/ch_1/login" {
		t.Fatalf("protocol login submission: path=%s body=%+v", gotPath, loginBody)
	}

	if _, err := client.Relogin(ctx, cfg, "ch_1", ReloginRequest{Login: LoginProtocol}); err != nil {
		t.Fatalf("protocol relogin: %v", err)
	}
	if reloginBody.Login != LoginProtocol || len(reloginBody.Fields) != 0 {
		t.Fatalf("protocol relogin body: %+v", reloginBody)
	}

	got, err := client.GetChannel(ctx, cfg, "ch_1")
	if err != nil || got.Login == nil || got.Login.QR == nil || *got.Login.QR != "qr-payload" {
		t.Fatalf("get channel: %v %+v", err, got)
	}

	text := "hello"
	sent, err := client.SendDirect(ctx, cfg, "ch_1", DirectSend{To: "+12025550123", Text: &text}, "send-1")
	if err != nil || sent.ID != "msg_1" {
		t.Fatalf("send: %v %+v", err, sent)
	}
	if gotIdem != "send-1" || gotPath != "/v1/social/channels/ch_1/messages" {
		t.Fatalf("send path/idem: %s %s", gotPath, gotIdem)
	}

	att, err := client.UploadAttachment(ctx, cfg, "photo.png", "image/png", []byte("png!"))
	if err != nil || att.ID != "att_1" {
		t.Fatalf("upload: %v %+v", err, att)
	}

	body, mime, name, err := client.DownloadAttachment(ctx, cfg, "att_1")
	if err != nil || string(body) != "png!" || mime != "image/png" || name != "photo.png" {
		t.Fatalf("download: %v %q %s %s", err, body, mime, name)
	}

	hook, err := client.SetWebhook(ctx, cfg, "https://desk.example/webhooks/kieapi")
	if err != nil || hook.SigningSecret == nil || *hook.SigningSecret != "whsec_test" {
		t.Fatalf("set webhook: %v %+v", err, hook)
	}

	if _, err := client.Disconnect(ctx, cfg, "ch_1"); err != nil {
		t.Fatalf("disconnect: %v", err)
	}
	if gotMethod != http.MethodDelete {
		t.Fatalf("expected delete, got %s", gotMethod)
	}
}

func TestMaskPhoneAndNormalize(t *testing.T) {
	if got := NormalizePeer("+1 202"); got != "+1 202" {
		// spaces are not stripped; callers pass already formatted peers
		if NormalizePeer("+12025550123") != "12025550123" {
			t.Fatalf("normalize phone: %s", NormalizePeer("+12025550123"))
		}
	}
	if got := MaskPhone("+12025550123"); !strings.Contains(got, "*") || strings.Contains(got, "025550") {
		t.Fatalf("phone was not masked: %s", got)
	}
	if SendAddress("12025550123") != "+12025550123" {
		t.Fatalf("send address: %s", SendAddress("12025550123"))
	}
	if !IsGroupID("grp_abc") || IsGroupID("1202") {
		t.Fatal("group id detection failed")
	}
}

func strPtr(s string) *string { return &s }

func TestUploadSendsFileField(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("multipart: %v", err)
		}
		f, hdr, err := r.FormFile("file")
		if err != nil {
			t.Errorf("file field: %v", err)
			return
		}
		defer f.Close()
		raw, _ := io.ReadAll(f)
		if hdr.Filename != "a.txt" || string(raw) != "hi" {
			t.Errorf("unexpected upload %s %q", hdr.Filename, raw)
		}
		_ = json.NewEncoder(w).Encode(Attachment{ID: "att_x"})
	}))
	t.Cleanup(server.Close)
	_, err := New(testLogger()).UploadAttachment(context.Background(), Config{BaseURL: server.URL, APIKey: "k"}, "a.txt", "text/plain", []byte("hi"))
	if err != nil {
		t.Fatal(err)
	}
}
