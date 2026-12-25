package kieapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/zerodha/logf"
)

const (
	defaultTimeout = 30 * time.Second
	maxDownload    = 100 * 1024 * 1024
)

// Config is the shared Team connection used by every KieAPI WhatsApp inbox.
type Config struct {
	BaseURL       string
	APIKey        string
	WebhookSecret string
}

func (c Config) Ready() bool {
	return strings.TrimSpace(c.BaseURL) != "" && strings.TrimSpace(c.APIKey) != ""
}

type Client struct {
	http *http.Client
	lo   *logf.Logger
}

func New(lo *logf.Logger) *Client {
	return &Client{
		http: &http.Client{Timeout: defaultTimeout},
		lo:   lo,
	}
}

func (c *Client) ListWhatsAppChannels(ctx context.Context, cfg Config) ([]Channel, error) {
	var out []Channel
	cursor := ""
	for {
		q := url.Values{}
		q.Set("platform", PlatformWhatsApp)
		q.Set("limit", "100")
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		var page Page[Channel]
		if err := c.doJSON(ctx, cfg, http.MethodGet, "/v1/social/channels?"+q.Encode(), "", nil, &page); err != nil {
			return nil, err
		}
		out = append(out, page.Items...)
		if page.NextCursor == nil || *page.NextCursor == "" {
			return out, nil
		}
		cursor = *page.NextCursor
	}
}

func (c *Client) CreateChannel(ctx context.Context, cfg Config, req CreateChannelRequest, idempotencyKey string) (Channel, error) {
	if err := rejectProtocolLogin(req.Login); err != nil {
		return Channel{}, err
	}
	var ch Channel
	err := c.doJSON(ctx, cfg, http.MethodPost, "/v1/social/channels", idempotencyKey, req, &ch)
	return ch, err
}

func (c *Client) GetChannel(ctx context.Context, cfg Config, channelID string) (Channel, error) {
	var ch Channel
	err := c.doJSON(ctx, cfg, http.MethodGet, "/v1/social/channels/"+url.PathEscape(channelID), "", nil, &ch)
	return ch, err
}

func (c *Client) Relogin(ctx context.Context, cfg Config, channelID string, req ReloginRequest) (Channel, error) {
	if err := rejectProtocolLogin(req.Login); err != nil {
		return Channel{}, err
	}
	var ch Channel
	err := c.doJSON(ctx, cfg, http.MethodPost, "/v1/social/channels/"+url.PathEscape(channelID)+"/relogin", "", req, &ch)
	return ch, err
}

func (c *Client) Disconnect(ctx context.Context, cfg Config, channelID string) (Channel, error) {
	var ch Channel
	err := c.doJSON(ctx, cfg, http.MethodDelete, "/v1/social/channels/"+url.PathEscape(channelID), "", nil, &ch)
	return ch, err
}

func (c *Client) SendDirect(ctx context.Context, cfg Config, channelID string, req DirectSend, idempotencyKey string) (Message, error) {
	var msg Message
	err := c.doJSON(ctx, cfg, http.MethodPost, "/v1/social/channels/"+url.PathEscape(channelID)+"/messages", idempotencyKey, req, &msg)
	return msg, err
}

func (c *Client) SendGroup(ctx context.Context, cfg Config, groupID string, req GroupSend, idempotencyKey string) (GroupMessage, error) {
	var msg GroupMessage
	err := c.doJSON(ctx, cfg, http.MethodPost, "/v1/social/groups/"+url.PathEscape(groupID)+"/messages", idempotencyKey, req, &msg)
	return msg, err
}

func (c *Client) UploadAttachment(ctx context.Context, cfg Config, filename, contentType string, body []byte) (Attachment, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, err := w.CreateFormFile("file", filename)
	if err != nil {
		return Attachment{}, err
	}
	if _, err := part.Write(body); err != nil {
		return Attachment{}, err
	}
	if err := w.Close(); err != nil {
		return Attachment{}, err
	}

	httpReq, err := c.newRequest(ctx, cfg, http.MethodPost, "/v1/social/attachments", "", &buf)
	if err != nil {
		return Attachment{}, err
	}
	httpReq.Header.Set("Content-Type", w.FormDataContentType())
	if contentType != "" {
		httpReq.Header.Set("X-Upload-Content-Type", contentType)
	}

	var att Attachment
	if err := c.do(httpReq, &att); err != nil {
		return Attachment{}, err
	}
	return att, nil
}

func (c *Client) DownloadAttachment(ctx context.Context, cfg Config, attachmentID string) ([]byte, string, string, error) {
	httpReq, err := c.newRequest(ctx, cfg, http.MethodGet, "/v1/social/attachments/"+url.PathEscape(attachmentID), "", nil)
	if err != nil {
		return nil, "", "", err
	}
	resp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, "", "", parseAPIError(resp)
	}
	limited := io.LimitReader(resp.Body, maxDownload+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, "", "", err
	}
	if len(data) > maxDownload {
		return nil, "", "", fmt.Errorf("attachment exceeds download limit")
	}
	filename := filenameFromDisposition(resp.Header.Get("Content-Disposition"))
	return data, resp.Header.Get("Content-Type"), filename, nil
}

func (c *Client) GetWebhook(ctx context.Context, cfg Config) (Webhook, error) {
	var hook Webhook
	err := c.doJSON(ctx, cfg, http.MethodGet, "/v1/social/webhook", "", nil, &hook)
	return hook, err
}

func (c *Client) SetWebhook(ctx context.Context, cfg Config, callbackURL string) (WebhookUpdate, error) {
	var hook WebhookUpdate
	err := c.doJSON(ctx, cfg, http.MethodPut, "/v1/social/webhook", "", Webhook{URL: &callbackURL}, &hook)
	return hook, err
}

func (c *Client) doJSON(ctx context.Context, cfg Config, method, path, idempotencyKey string, payload any, dest any) error {
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := c.newRequest(ctx, cfg, method, path, idempotencyKey, body)
	if err != nil {
		return err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return c.do(req, dest)
}

func (c *Client) newRequest(ctx context.Context, cfg Config, method, path, idempotencyKey string, body io.Reader) (*http.Request, error) {
	if !cfg.Ready() {
		return nil, fmt.Errorf("kieapi base url and api key are required")
	}
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	req, err := http.NewRequestWithContext(ctx, method, base+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	req.Header.Set("Accept", "application/json")
	if idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", idempotencyKey)
	}
	return req, nil
}

func (c *Client) do(req *http.Request, dest any) error {
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return parseAPIError(resp)
	}
	if dest == nil || resp.StatusCode == http.StatusNoContent {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(dest)
}

func parseAPIError(resp *http.Response) error {
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var envelope struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(raw, &envelope)
	code := envelope.Error.Code
	msg := envelope.Error.Message
	if code == "" {
		code = envelope.Code
	}
	if msg == "" {
		msg = envelope.Message
	}
	if msg == "" {
		msg = strings.TrimSpace(string(raw))
	}
	if msg == "" {
		msg = resp.Status
	}
	return &APIError{Status: resp.StatusCode, Code: code, Message: msg}
}

func rejectProtocolLogin(login string) error {
	if strings.EqualFold(strings.TrimSpace(login), "protocol") {
		return &APIError{Status: 400, Code: "validation_error", Message: "protocol login is not supported"}
	}
	return nil
}

func filenameFromDisposition(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	lower := strings.ToLower(v)
	if i := strings.Index(lower, "filename*="); i >= 0 {
		rest := strings.TrimSpace(v[i+len("filename*="):])
		rest = strings.TrimPrefix(rest, "UTF-8''")
		rest = strings.Trim(rest, `"`)
		if decoded, err := url.QueryUnescape(rest); err == nil {
			return decoded
		}
		return rest
	}
	if i := strings.Index(lower, "filename="); i >= 0 {
		return strings.Trim(strings.TrimSpace(v[i+len("filename="):]), `"`)
	}
	return ""
}
