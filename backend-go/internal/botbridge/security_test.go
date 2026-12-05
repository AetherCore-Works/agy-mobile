package botbridge

import (
	"encoding/json"
	"testing"

	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/config"
)

func TestSecurity_TelegramVerifyWebhookSecretFailClosed(t *testing.T) {
	emptyBot := &TelegramBot{Cfg: config.GatewaySettings{TelegramWebhookSecret: ""}}
	if emptyBot.VerifyWebhookSecret("") || emptyBot.VerifyWebhookSecret("anything") {
		t.Fatal("empty TelegramWebhookSecret must fail closed")
	}

	cfgBot := &TelegramBot{Cfg: config.GatewaySettings{TelegramWebhookSecret: "tg-secret-xyz"}}
	if cfgBot.VerifyWebhookSecret("") || cfgBot.VerifyWebhookSecret("wrong") {
		t.Fatal("wrong Telegram webhook secret must fail")
	}
	if !cfgBot.VerifyWebhookSecret("tg-secret-xyz") {
		t.Fatal("matching Telegram webhook secret must pass")
	}
}

func TestSecurity_TelegramForwardedDetection(t *testing.T) {
	var msg TelegramMessage
	if err := json.Unmarshal([]byte(`{"message_id":1,"chat":{"id":10,"type":"private"},"text":"hi","forward_origin":{"type":"user","date":1700000000}}`), &msg); err != nil {
		t.Fatal(err)
	}
	if !msg.IsForwarded() {
		t.Fatal("expected forward_origin message to be detected as forwarded")
	}

	legacy := TelegramMessage{ForwardFrom: &TelegramUser{ID: 99}}
	if !legacy.IsForwarded() {
		t.Fatal("expected forward_from message to be detected as forwarded")
	}

	normal := TelegramMessage{Text: "direct command"}
	if normal.IsForwarded() {
		t.Fatal("normal message must not be marked as forwarded")
	}
}
