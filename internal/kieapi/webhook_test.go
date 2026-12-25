package kieapi

import (
	"encoding/json"
	"testing"
)

func TestVerifySignature(t *testing.T) {
	body := []byte(`{"type":"message.received"}`)
	secret := "whsec_test"
	sig := SignBody(body, secret)
	if !VerifySignature(body, sig, secret) {
		t.Fatal("valid signature rejected")
	}
	if VerifySignature(body, sig, "other") {
		t.Fatal("wrong secret accepted")
	}
	if VerifySignature([]byte(`{}`), sig, secret) {
		t.Fatal("tampered body accepted")
	}
	if VerifySignature(body, "", secret) || VerifySignature(body, sig, "") {
		t.Fatal("empty signature or secret accepted")
	}
}

func TestParseEventDirectAndGroup(t *testing.T) {
	direct := []byte(`{"id":"evt_1","type":"message.received","channel_id":"ch_1","data":{"id":"msg_1","channel_id":"ch_1","direction":"incoming","peer":"+12025550123","text":"hello","status":"received"}}`)
	parsed, err := ParseEvent(direct)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Message == nil || parsed.Message.ID != "msg_1" || parsed.ChannelID != "ch_1" {
		t.Fatalf("direct parse: %+v", parsed)
	}

	group := []byte(`{"type":"group.message.received","data":{"id":"gmsg_1","channel_id":"ch_1","group_id":"grp_9","sender":"alice","text":"hi all","direction":"incoming"}}`)
	parsed, err = ParseEvent(group)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.GroupMessage == nil || parsed.GroupMessage.GroupID != "grp_9" {
		t.Fatalf("group parse: %+v", parsed)
	}

	topLevel, _ := json.Marshal(Message{ID: "msg_2", ChannelID: "ch_2", Peer: "1555", Direction: "incoming"})
	parsed, err = ParseEvent(append([]byte(`{"type":"message.received","channel_id":"ch_2","message":`), append(topLevel, '}')...))
	if err != nil || parsed.Message == nil || parsed.Message.ID != "msg_2" {
		t.Fatalf("nested message parse: %v %+v", err, parsed)
	}
}
