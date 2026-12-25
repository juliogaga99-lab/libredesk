package kieapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
)

// VerifySignature checks X-Spider-Signature (sha256=HMAC-SHA256 of the raw body).
func VerifySignature(body []byte, header, secret string) bool {
	if secret == "" || header == "" {
		return false
	}
	got := strings.TrimSpace(header)
	got = strings.TrimPrefix(got, "sha256=")
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	want := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(strings.ToLower(got)), []byte(want))
}

func SignBody(body []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// Event is a Team webhook delivery. Payload fields may sit at the top level or under data/message.
type Event struct {
	ID           string          `json:"id"`
	Type         string          `json:"type"`
	ChannelID    string          `json:"channel_id"`
	CreatedAt    string          `json:"created_at"`
	Data         json.RawMessage `json:"data"`
	Message      json.RawMessage `json:"message"`
	GroupMessage json.RawMessage `json:"group_message"`
	Channel      json.RawMessage `json:"channel"`
}

type ParsedEvent struct {
	ID           string
	Type         string
	ChannelID    string
	Message      *Message
	GroupMessage *GroupMessage
	Channel      *Channel
}

func ParseEvent(body []byte) (ParsedEvent, error) {
	var raw Event
	if err := json.Unmarshal(body, &raw); err != nil {
		return ParsedEvent{}, err
	}
	out := ParsedEvent{ID: raw.ID, Type: raw.Type, ChannelID: raw.ChannelID}

	payload := firstRaw(raw.Data, raw.Message, raw.GroupMessage, raw.Channel)
	if len(payload) == 0 {
		payload = body
	}

	switch {
	case strings.HasPrefix(raw.Type, "group.") || raw.Type == EventGroupMessageReceived || looksLikeGroup(payload):
		var gm GroupMessage
		if err := json.Unmarshal(payload, &gm); err == nil && (gm.ID != "" || gm.GroupID != "") {
			out.GroupMessage = &gm
			if out.ChannelID == "" {
				out.ChannelID = gm.ChannelID
			}
		}
	case strings.HasPrefix(raw.Type, "channel."):
		var ch Channel
		if err := json.Unmarshal(payload, &ch); err == nil && ch.ID != "" {
			out.Channel = &ch
			if out.ChannelID == "" {
				out.ChannelID = ch.ID
			}
		} else {
			var wrap struct {
				ChannelID string `json:"channel_id"`
				ID        string `json:"id"`
				Status    string `json:"status"`
			}
			if err := json.Unmarshal(payload, &wrap); err == nil {
				if out.ChannelID == "" {
					out.ChannelID = firstNonEmpty(wrap.ChannelID, wrap.ID)
				}
			}
		}
	default:
		var msg Message
		if err := json.Unmarshal(payload, &msg); err == nil && (msg.ID != "" || msg.Peer != "") {
			out.Message = &msg
			if out.ChannelID == "" {
				out.ChannelID = msg.ChannelID
			}
		}
		if out.GroupMessage == nil && looksLikeGroup(payload) {
			var gm GroupMessage
			if err := json.Unmarshal(payload, &gm); err == nil && gm.GroupID != "" {
				out.GroupMessage = &gm
				out.Message = nil
				if out.ChannelID == "" {
					out.ChannelID = gm.ChannelID
				}
			}
		}
	}
	return out, nil
}

func firstRaw(parts ...json.RawMessage) json.RawMessage {
	for _, p := range parts {
		if len(p) > 0 && string(p) != "null" {
			return p
		}
	}
	return nil
}

func looksLikeGroup(payload json.RawMessage) bool {
	var probe struct {
		GroupID string `json:"group_id"`
	}
	return json.Unmarshal(payload, &probe) == nil && probe.GroupID != ""
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
