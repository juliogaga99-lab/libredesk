// Package kieapiwhatsapp implements a LibreDesk inbox backed by one KieAPI WhatsApp channel.
package kieapiwhatsapp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/abhinavxd/libredesk/internal/conversation/models"
	"github.com/abhinavxd/libredesk/internal/inbox"
	"github.com/abhinavxd/libredesk/internal/kieapi"
	"github.com/abhinavxd/libredesk/internal/stringutil"
	"github.com/zerodha/logf"
)

const ChannelKieAPIWhatsApp = "kieapi_whatsapp"

const sendTimeout = 2 * time.Minute

// Config is stored on the inbox. Team credentials live in shared settings.
type Config struct {
	ChannelID string `json:"channel_id"`
	AccountID string `json:"account_id,omitempty"`
}

type SendMeta struct {
	To      string `json:"to"`
	GroupID string `json:"group_id,omitempty"`
}

type ConfigProvider interface {
	KieAPIConfig() (kieapi.Config, error)
}

type IdentityStore interface {
	GetChannelRecipientContext(ctx context.Context, contactID int, channel, accountID string) (string, error)
}

type SourceIDUpdater interface {
	UpdateMessageSourceID(messageUUID, sourceID string) error
}

type Inbox struct {
	id            int
	name          string
	config        Config
	client        *kieapi.Client
	provider      ConfigProvider
	users         IdentityStore
	sourceUpdater SourceIDUpdater
	lo            *logf.Logger
}

type Opts struct {
	ID            int
	Name          string
	Config        Config
	Client        *kieapi.Client
	Provider      ConfigProvider
	Users         IdentityStore
	SourceUpdater SourceIDUpdater
	Lo            *logf.Logger
}

func New(opts Opts) (*Inbox, error) {
	if opts.Client == nil {
		return nil, fmt.Errorf("kieapi client is required")
	}
	if opts.Provider == nil {
		return nil, fmt.Errorf("kieapi config provider is required")
	}
	if opts.Users == nil {
		return nil, fmt.Errorf("identity store is required")
	}
	if opts.Lo == nil {
		return nil, fmt.Errorf("logger is required")
	}
	if strings.TrimSpace(opts.Config.ChannelID) == "" {
		return nil, fmt.Errorf("channel_id is required")
	}
	return &Inbox{
		id:            opts.ID,
		name:          opts.Name,
		config:        opts.Config,
		client:        opts.Client,
		provider:      opts.Provider,
		users:         opts.Users,
		sourceUpdater: opts.SourceUpdater,
		lo:            opts.Lo,
	}, nil
}

func (w *Inbox) Identifier() int          { return w.id }
func (w *Inbox) Config() Config           { return w.config }
func (w *Inbox) Channel() string          { return ChannelKieAPIWhatsApp }
func (w *Inbox) Name() string             { return w.name }
func (w *Inbox) FromAddress() string      { return "" }
func (w *Inbox) ReplyToAddress() string   { return "" }
func (w *Inbox) FromNameTemplate() string { return "" }
func (w *Inbox) Close() error             { return nil }
func (w *Inbox) Receive(ctx context.Context) error {
	return nil
}

func (w *Inbox) Send(message models.OutboundMessage) error {
	cfg, err := w.provider.KieAPIConfig()
	if err != nil {
		return err
	}
	if !cfg.Ready() {
		return fmt.Errorf("kieapi is not configured")
	}

	meta, err := parseSendMeta(message.Meta)
	if err != nil {
		return fmt.Errorf("parsing kieapi send meta: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), sendTimeout)
	defer cancel()

	recipient := meta.To
	if recipient == "" && meta.GroupID == "" {
		recipient, err = w.users.GetChannelRecipientContext(ctx, message.MessageReceiverID, ChannelKieAPIWhatsApp, w.config.ChannelID)
		if err != nil {
			return fmt.Errorf("resolving kieapi recipient: %w", err)
		}
	}
	if recipient == "" && meta.GroupID == "" {
		return fmt.Errorf("missing kieapi recipient for contact %d", message.MessageReceiverID)
	}

	text := strings.TrimSpace(textBody(message))
	var attachmentID *string
	if len(message.Attachments) > 0 {
		if len(message.Attachments) > 1 {
			return fmt.Errorf("kieapi accepts one attachment per message, got %d", len(message.Attachments))
		}
		att := message.Attachments[0]
		uploaded, err := w.client.UploadAttachment(ctx, cfg, att.Name, att.ContentType, att.Content)
		if err != nil {
			return fmt.Errorf("uploading attachment to kieapi: %w", err)
		}
		attachmentID = &uploaded.ID
	}
	if text == "" && attachmentID == nil {
		return fmt.Errorf("outbound message has no content")
	}

	idempotencyKey := message.UUID
	if idempotencyKey == "" {
		idempotencyKey = fmt.Sprintf("libredesk-%d", time.Now().UnixNano())
	}

	var sourceID string
	if meta.GroupID != "" || kieapi.IsGroupID(recipient) {
		groupID := meta.GroupID
		if groupID == "" {
			groupID = recipient
		}
		req := kieapi.GroupSend{AttachmentID: attachmentID}
		if text != "" {
			req.Text = &text
		}
		sent, err := w.client.SendGroup(ctx, cfg, groupID, req, idempotencyKey)
		if err != nil {
			return err
		}
		sourceID = sent.ID
	} else {
		req := kieapi.DirectSend{To: kieapi.SendAddress(recipient), AttachmentID: attachmentID}
		if text != "" {
			req.Text = &text
		}
		sent, err := w.client.SendDirect(ctx, cfg, w.config.ChannelID, req, idempotencyKey)
		if err != nil {
			return err
		}
		sourceID = sent.ID
	}

	if sourceID != "" && w.sourceUpdater != nil {
		if upErr := w.sourceUpdater.UpdateMessageSourceID(message.UUID, sourceID); upErr != nil {
			w.lo.Error("failed to persist kieapi source id", "message_uuid", message.UUID, "source_id", sourceID, "error", upErr)
		}
	}
	return nil
}

func parseSendMeta(raw json.RawMessage) (SendMeta, error) {
	var meta SendMeta
	if len(raw) == 0 {
		return meta, nil
	}
	var envelope struct {
		KieAPI json.RawMessage `json:"kieapi"`
	}
	if err := json.Unmarshal(raw, &envelope); err == nil && len(envelope.KieAPI) > 0 {
		if err := json.Unmarshal(envelope.KieAPI, &meta); err != nil {
			return meta, err
		}
		return meta, nil
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		return meta, err
	}
	return meta, nil
}

func textBody(m models.OutboundMessage) string {
	if m.ContentType == models.ContentTypeHTML && m.Content != "" {
		return stringutil.HTML2WhatsApp(m.Content)
	}
	if m.TextContent != "" {
		return m.TextContent
	}
	return m.Content
}

// Keep the inbox.Inbox interface honest.
var _ inbox.Inbox = (*Inbox)(nil)
