package kieapiwhatsapp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/abhinavxd/libredesk/internal/attachment"
	"github.com/abhinavxd/libredesk/internal/conversation/models"
	"github.com/abhinavxd/libredesk/internal/kieapi"
	"github.com/zerodha/logf"
)

type stubProvider struct{ cfg kieapi.Config }

func (s stubProvider) KieAPIConfig() (kieapi.Config, error) { return s.cfg, nil }

type stubUsers struct{ id string }

func (s stubUsers) GetChannelRecipientContext(context.Context, int, string, string) (string, error) {
	return s.id, nil
}

type stubSource struct{ last string }

func (s *stubSource) UpdateMessageSourceID(_, sourceID string) error {
	s.last = sourceID
	return nil
}

func testInbox(t *testing.T, serverURL, recipient string) (*Inbox, *stubSource) {
	t.Helper()
	lo := logf.New(logf.Opts{Level: logf.FatalLevel})
	src := &stubSource{}
	inb, err := New(Opts{
		ID:            7,
		Name:          "WA",
		Config:        Config{ChannelID: "ch_1"},
		Client:        kieapi.New(&lo),
		Provider:      stubProvider{cfg: kieapi.Config{BaseURL: serverURL, APIKey: "team"}},
		Users:         stubUsers{id: recipient},
		SourceUpdater: src,
		Lo:            &lo,
	})
	if err != nil {
		t.Fatal(err)
	}
	return inb, src
}

func TestSendTextUsesIdempotencyKey(t *testing.T) {
	var gotIdem, gotTo, gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotIdem = r.Header.Get("Idempotency-Key")
		gotAuth = r.Header.Get("Authorization")
		var req kieapi.DirectSend
		_ = json.NewDecoder(r.Body).Decode(&req)
		gotTo = req.To
		_ = json.NewEncoder(w).Encode(kieapi.Message{ID: "msg_out"})
	}))
	t.Cleanup(server.Close)

	inb, src := testInbox(t, server.URL, "12025550123")
	if err := inb.Send(models.OutboundMessage{UUID: "uuid-1", TextContent: "hello", MessageReceiverID: 3}); err != nil {
		t.Fatal(err)
	}
	if gotIdem != "uuid-1" || gotTo != "+12025550123" || gotAuth != "Bearer team" {
		t.Fatalf("send headers/body idem=%s to=%s auth=%s", gotIdem, gotTo, gotAuth)
	}
	if src.last != "msg_out" {
		t.Fatalf("source id not persisted: %s", src.last)
	}
}

func TestSendAttachmentUploadsFirst(t *testing.T) {
	var uploaded, sent bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/social/attachments":
			uploaded = true
			_ = json.NewEncoder(w).Encode(kieapi.Attachment{ID: "att_9"})
		case "/v1/social/channels/ch_1/messages":
			sent = true
			var req kieapi.DirectSend
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.AttachmentID == nil || *req.AttachmentID != "att_9" {
				t.Errorf("missing attachment id: %+v", req)
			}
			_ = json.NewEncoder(w).Encode(kieapi.Message{ID: "msg_att"})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	inb, _ := testInbox(t, server.URL, "1555")
	err := inb.Send(models.OutboundMessage{
		UUID:        "uuid-att",
		TextContent: "see file",
		Attachments: attachment.Attachments{{Name: "a.txt", ContentType: "text/plain", Content: []byte("hi")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !uploaded || !sent {
		t.Fatalf("uploaded=%v sent=%v", uploaded, sent)
	}
}

func TestSendRejectsMissingRecipient(t *testing.T) {
	inb, _ := testInbox(t, "http://127.0.0.1:1", "")
	if err := inb.Send(models.OutboundMessage{UUID: "u", TextContent: "hi"}); err == nil {
		t.Fatal("expected missing recipient error")
	}
}
