package kieapi

import "time"

const (
	PlatformWhatsApp = "whatsapp"

	LoginQR       = "qr"
	LoginPhone    = "phone"
	LoginProtocol = "protocol"

	StatusPending       = "pending"
	StatusConnected     = "connected"
	StatusLoginRequired = "login_required"
	StatusDisconnected  = "disconnected"
	StatusPaused        = "paused"

	EventMessageReceived      = "message.received"
	EventMessageSent          = "message.sent"
	EventMessageFailed        = "message.failed"
	EventGroupMessageReceived = "group.message.received"
	EventChannelConnected     = "channel.connected"
	EventChannelDisconnected  = "channel.disconnected"
	EventChannelLoginRequired = "channel.login_required"

	SignatureHeader = "X-Spider-Signature"
	EventIDHeader   = "X-Spider-Event-Id"
)

// Proxy is the per-account outbound proxy. Password is write-only.
type Proxy struct {
	Protocol string `json:"protocol"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
}

// ProxyView is the public proxy summary without credentials.
type ProxyView struct {
	Protocol string  `json:"protocol"`
	Host     string  `json:"host"`
	Port     int     `json:"port"`
	Username *string `json:"username,omitempty"`
}

type LoginField struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	Options []string `json:"options,omitempty"`
}

type Login struct {
	Type         string       `json:"type"`
	QR           *string      `json:"qr"`
	Code         *string      `json:"code"`
	Fields       []LoginField `json:"fields,omitempty"`
	Instructions *string      `json:"instructions"`
}

type ErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type Channel struct {
	ID          string       `json:"id"`
	Platform    string       `json:"platform"`
	Name        *string      `json:"name"`
	AccountID   *string      `json:"account_id"`
	Status      string       `json:"status"`
	Login       *Login       `json:"login"`
	Proxy       *ProxyView   `json:"proxy"`
	CreatedAt   time.Time    `json:"created_at"`
	ConnectedAt *time.Time   `json:"connected_at"`
	LoginError  *ErrorDetail `json:"login_error"`
}

type Page[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

type CreateChannelRequest struct {
	Platform string            `json:"platform"`
	Login    string            `json:"login,omitempty"`
	Fields   map[string]string `json:"fields,omitempty"`
	Proxy    Proxy             `json:"proxy"`
}

type ReloginRequest struct {
	Login  string            `json:"login,omitempty"`
	Fields map[string]string `json:"fields,omitempty"`
	Proxy  *Proxy            `json:"proxy,omitempty"`
}

type SubmitLoginRequest struct {
	Fields map[string]string `json:"fields"`
}

type Attachment struct {
	ID       string  `json:"id"`
	MIMEType string  `json:"mime_type"`
	Size     int     `json:"size"`
	Filename *string `json:"filename"`
}

type Message struct {
	ID          string       `json:"id"`
	ChannelID   string       `json:"channel_id"`
	Direction   string       `json:"direction"`
	Text        *string      `json:"text"`
	Attachments []Attachment `json:"attachments"`
	Status      string       `json:"status"`
	Peer        string       `json:"peer"`
	PeerName    *string      `json:"peer_name"`
	CreatedAt   time.Time    `json:"created_at"`
}

type GroupMessage struct {
	ID          string       `json:"id"`
	ChannelID   string       `json:"channel_id"`
	Direction   string       `json:"direction"`
	Text        *string      `json:"text"`
	Attachments []Attachment `json:"attachments"`
	Status      string       `json:"status"`
	GroupID     string       `json:"group_id"`
	Sender      string       `json:"sender"`
	SenderPeer  *string      `json:"sender_peer"`
	SenderName  *string      `json:"sender_name"`
	CreatedAt   time.Time    `json:"created_at"`
}

type DirectSend struct {
	To           string  `json:"to"`
	Text         *string `json:"text,omitempty"`
	AttachmentID *string `json:"attachment_id,omitempty"`
}

type GroupSend struct {
	Text         *string `json:"text,omitempty"`
	AttachmentID *string `json:"attachment_id,omitempty"`
}

type Webhook struct {
	URL *string `json:"url"`
}

type WebhookUpdate struct {
	URL           *string `json:"url"`
	SigningSecret *string `json:"signing_secret,omitempty"`
}

type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return e.Code
}
