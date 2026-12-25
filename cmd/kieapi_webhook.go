package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/abhinavxd/libredesk/internal/attachment"
	cmodels "github.com/abhinavxd/libredesk/internal/conversation/models"
	"github.com/abhinavxd/libredesk/internal/envelope"
	"github.com/abhinavxd/libredesk/internal/inbox"
	"github.com/abhinavxd/libredesk/internal/kieapi"
	"github.com/valyala/fasthttp"
	"github.com/volatiletech/null/v9"
	"github.com/zerodha/fastglue"
)

func handleKieAPIWebhook(r *fastglue.Request) error {
	app := r.Context.(*App)
	body := append([]byte(nil), r.RequestCtx.PostBody()...)
	cfg, err := app.KieAPIConfig()
	if err != nil {
		return sendErrorEnvelope(r, err)
	}
	if cfg.WebhookSecret == "" {
		app.lo.Error("kieapi webhook rejected: signing secret not configured")
		return r.SendErrorEnvelope(fasthttp.StatusServiceUnavailable, app.i18n.T("admin.kieapi.error.webhookSecret"), nil, envelope.GeneralError)
	}
	signature := string(r.RequestCtx.Request.Header.Peek(kieapi.SignatureHeader))
	if !kieapi.VerifySignature(body, signature, cfg.WebhookSecret) {
		app.lo.Warn("kieapi webhook signature verification failed")
		return r.SendErrorEnvelope(fasthttp.StatusUnauthorized, app.i18n.T("admin.kieapi.error.invalidSignature"), nil, envelope.PermissionError)
	}

	eventID := string(r.RequestCtx.Request.Header.Peek(kieapi.EventIDHeader))
	event, err := kieapi.ParseEvent(body)
	if err != nil {
		return r.SendErrorEnvelope(fasthttp.StatusBadRequest, app.i18n.T("admin.kieapi.error.invalidPayload"), nil, envelope.InputError)
	}
	if eventID == "" {
		eventID = event.ID
	}
	if eventID != "" {
		seen, err := app.kieapiStore.EventSeen(eventID)
		if err != nil {
			return sendErrorEnvelope(r, envelope.NewError(envelope.GeneralError, app.i18n.T("globals.messages.somethingWentWrong"), nil))
		}
		if seen {
			return r.SendEnvelope(true)
		}
	}

	if err := processKieAPIEvent(context.Background(), app, event); err != nil {
		app.lo.Error("error processing kieapi webhook", "event_id", eventID, "type", event.Type, "error", err)
		return r.SendErrorEnvelope(fasthttp.StatusInternalServerError, app.i18n.T("admin.kieapi.error.webhookFailed"), nil, envelope.GeneralError)
	}
	if err := app.kieapiStore.RememberEvent(eventID); err != nil {
		app.lo.Error("error recording kieapi webhook event", "event_id", eventID, "error", err)
	}
	return r.SendEnvelope(true)
}

func processKieAPIEvent(ctx context.Context, app *App, event kieapi.ParsedEvent) error {
	switch event.Type {
	case kieapi.EventChannelDisconnected, kieapi.EventChannelLoginRequired, kieapi.EventChannelConnected:
		status := ""
		loginError := ""
		if event.Channel != nil {
			status = event.Channel.Status
			loginError = kieapi.LoginErrorText(*event.Channel)
		}
		if status == "" {
			switch event.Type {
			case kieapi.EventChannelDisconnected:
				status = kieapi.StatusDisconnected
			case kieapi.EventChannelLoginRequired:
				status = kieapi.StatusLoginRequired
			case kieapi.EventChannelConnected:
				status = kieapi.StatusConnected
			}
		}
		if event.ChannelID != "" {
			_ = app.kieapiStore.UpdateStatus(event.ChannelID, status, loginError, "", "")
		}
		return nil
	case kieapi.EventMessageFailed:
		if event.Message != nil {
			return app.conversation.ApplyKieAPIMessageStatus(event.Message.ID, cmodels.MessageStatusFailed)
		}
		return nil
	case kieapi.EventMessageSent:
		if event.Message != nil {
			if exists, err := app.conversation.MessageExists(event.Message.ID); err != nil {
				return err
			} else if exists {
				return app.conversation.ApplyKieAPIMessageStatus(event.Message.ID, cmodels.MessageStatusSent)
			}
			if event.Message.Direction == "outgoing" {
				return ingestKieAPIDirectMessage(ctx, app, event.ChannelID, *event.Message, true)
			}
		}
		if event.GroupMessage != nil && event.GroupMessage.Direction == "outgoing" {
			return ingestKieAPIGroupMessage(ctx, app, event.ChannelID, *event.GroupMessage, true)
		}
		return nil
	default:
		if event.GroupMessage != nil {
			return ingestKieAPIGroupMessage(ctx, app, event.ChannelID, *event.GroupMessage, event.GroupMessage.Direction == "outgoing")
		}
		if event.Message != nil {
			outgoing := event.Message.Direction == "outgoing"
			return ingestKieAPIDirectMessage(ctx, app, event.ChannelID, *event.Message, outgoing)
		}
		return nil
	}
}

func ingestKieAPIDirectMessage(ctx context.Context, app *App, channelID string, msg kieapi.Message, outgoing bool) error {
	if msg.ID == "" {
		return nil
	}
	if exists, err := app.conversation.MessageExists(msg.ID); err != nil {
		return err
	} else if exists {
		return nil
	}
	inboxID, err := kieapiInboxID(app, firstNonEmpty(channelID, msg.ChannelID))
	if err != nil {
		app.lo.Warn("dropping kieapi message for unknown channel", "channel_id", channelID, "message_id", msg.ID)
		return nil
	}
	peer := kieapi.NormalizePeer(msg.Peer)
	if peer == "" {
		app.lo.Warn("dropping kieapi message without a peer", "message_id", msg.ID)
		return nil
	}
	name := app.i18n.T("admin.kieapi.defaultContact")
	if msg.PeerName != nil && *msg.PeerName != "" {
		name = *msg.PeerName
	}
	contactID, err := upsertKieAPIContact(app, inboxID, channelID, peer, name)
	if err != nil {
		return err
	}
	contact, err := app.user.GetContactOrVisitor(contactID, "")
	if err != nil {
		return err
	}
	if !contact.Enabled {
		return nil
	}
	atts, err := downloadKieAPIAttachments(ctx, app, msg.Attachments)
	if err != nil {
		return err
	}
	return insertKieAPIConversationMessage(app, inboxID, contactID, msg.ID, textOrPlaceholder(app, msg.Text, atts), atts, outgoing, map[string]any{
		"kieapi": map[string]any{"to": peer, "channel_id": channelID},
	})
}

func ingestKieAPIGroupMessage(ctx context.Context, app *App, channelID string, msg kieapi.GroupMessage, outgoing bool) error {
	if msg.ID == "" || msg.GroupID == "" {
		return nil
	}
	if exists, err := app.conversation.MessageExists(msg.ID); err != nil {
		return err
	} else if exists {
		return nil
	}
	inboxID, err := kieapiInboxID(app, firstNonEmpty(channelID, msg.ChannelID))
	if err != nil {
		app.lo.Warn("dropping kieapi group message for unknown channel", "channel_id", channelID, "message_id", msg.ID)
		return nil
	}
	groupName := app.i18n.T("admin.kieapi.defaultGroup")
	contactID, err := upsertKieAPIContact(app, inboxID, channelID, msg.GroupID, groupName)
	if err != nil {
		return err
	}
	atts, err := downloadKieAPIAttachments(ctx, app, msg.Attachments)
	if err != nil {
		return err
	}
	content := textOrPlaceholder(app, msg.Text, atts)
	if !outgoing {
		sender := msg.Sender
		if msg.SenderName != nil && *msg.SenderName != "" {
			sender = *msg.SenderName
		} else if msg.SenderPeer != nil && *msg.SenderPeer != "" {
			sender = kieapi.MaskPhone(*msg.SenderPeer)
		}
		if sender != "" && content != "" {
			content = sender + ": " + content
		} else if sender != "" {
			content = sender
		}
	}
	return insertKieAPIConversationMessage(app, inboxID, contactID, msg.ID, content, atts, outgoing, map[string]any{
		"kieapi": map[string]any{"group_id": msg.GroupID, "channel_id": channelID},
	})
}

func insertKieAPIConversationMessage(app *App, inboxID, contactID int, sourceID, content string, atts attachment.Attachments, outgoing bool, meta map[string]any) error {
	inbRec, err := app.inbox.GetDBRecord(inboxID)
	if err != nil {
		return err
	}
	isNew := false
	conversationID, conversationUUID, err := app.conversation.GetLatestOpenConversationForContact(contactID, inboxID)
	if errors.Is(err, sql.ErrNoRows) && inbRec.ReopenWindowHours > 0 {
		conversationID, conversationUUID, err = app.conversation.GetReopenableConversationForContact(contactID, inboxID, inbRec.ReopenWindowHours)
	}
	if errors.Is(err, sql.ErrNoRows) {
		conversationID, conversationUUID, err = app.conversation.CreateConversation(
			contactID, inboxID, content, time.Now(), "", false, nil, nil, 0, 0,
		)
		if err != nil {
			return fmt.Errorf("creating conversation: %w", err)
		}
		isNew = true
	} else if err != nil {
		return err
	}

	senderID := contactID
	senderType := cmodels.SenderTypeContact
	msgType := cmodels.MessageIncoming
	status := cmodels.MessageStatusReceived
	if outgoing {
		systemUser, err := app.user.GetSystemUser()
		if err != nil {
			return err
		}
		senderID = systemUser.ID
		senderType = cmodels.SenderTypeAgent
		msgType = cmodels.MessageOutgoing
		status = cmodels.MessageStatusSent
	}
	metaJSON, _ := json.Marshal(meta)
	incoming := cmodels.Message{
		Channel:          inbox.ChannelKieAPIWhatsApp,
		ConversationID:   conversationID,
		ConversationUUID: conversationUUID,
		SenderID:         senderID,
		SenderType:       senderType,
		Type:             msgType,
		Status:           status,
		InboxID:          inboxID,
		Content:          content,
		ContentType:      cmodels.ContentTypeText,
		SourceID:         null.StringFrom(sourceID),
		Attachments:      atts,
		Meta:             metaJSON,
	}
	_, err = app.conversation.ProcessIncomingKieAPIMessage(incoming, isNew)
	return err
}

func upsertKieAPIContact(app *App, inboxID int, channelID, identifier, name string) (int, error) {
	first, last := splitContactName(app, name)
	id, err := app.user.UpsertContactByChannelIdentity(inbox.ChannelKieAPIWhatsApp, identifier, first, last, time.Now())
	if err != nil {
		return 0, err
	}
	if err := app.user.RegisterChannelAccount(id, inbox.ChannelKieAPIWhatsApp, identifier, channelID); err != nil {
		app.lo.Warn("error registering kieapi channel account", "contact_id", id, "error", err)
	}
	return id, nil
}

func downloadKieAPIAttachments(ctx context.Context, app *App, items []kieapi.Attachment) (attachment.Attachments, error) {
	if len(items) == 0 {
		return nil, nil
	}
	cfg, err := app.KieAPIConfig()
	if err != nil {
		return nil, err
	}
	var out attachment.Attachments
	for _, item := range items {
		dlCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		body, contentType, filename, err := app.kieapiClient.DownloadAttachment(dlCtx, cfg, item.ID)
		cancel()
		if err != nil {
			return nil, fmt.Errorf("downloading kieapi attachment %s: %w", item.ID, err)
		}
		if filename == "" && item.Filename != nil {
			filename = *item.Filename
		}
		if filename == "" {
			filename = item.ID
		}
		if contentType == "" {
			contentType = item.MIMEType
		}
		out = append(out, attachment.Attachment{
			Name:        filename,
			ContentType: contentType,
			Content:     body,
			Size:        len(body),
			Disposition: attachment.DispositionAttachment,
		})
	}
	return out, nil
}

func kieapiInboxID(app *App, channelID string) (int, error) {
	if channelID == "" {
		return 0, sql.ErrNoRows
	}
	acc, err := app.kieapiStore.GetByChannelID(channelID)
	if err != nil {
		return 0, err
	}
	if !acc.InboxID.Valid {
		return 0, sql.ErrNoRows
	}
	rec, err := app.inbox.GetDBRecord(acc.InboxID.Int)
	if err != nil {
		return 0, err
	}
	if !rec.Enabled || rec.Channel != inbox.ChannelKieAPIWhatsApp {
		return 0, sql.ErrNoRows
	}
	return rec.ID, nil
}

func textOrPlaceholder(app *App, text *string, atts attachment.Attachments) string {
	if text != nil && strings.TrimSpace(*text) != "" {
		return *text
	}
	if len(atts) > 0 {
		return ""
	}
	return app.i18n.T("admin.kieapi.emptyMessage")
}

func splitContactName(app *App, name string) (string, string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return app.i18n.T("admin.kieapi.defaultContact"), ""
	}
	parts := strings.SplitN(name, " ", 2)
	if len(parts) == 1 {
		return parts[0], ""
	}
	return parts[0], parts[1]
}
