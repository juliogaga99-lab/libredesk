package migrations

import (
	"github.com/jmoiron/sqlx"
	"github.com/knadh/koanf/v2"
	"github.com/knadh/stuffbin"
)

func V2_12_0(db *sqlx.DB, fs stuffbin.FileSystem, ko *koanf.Koanf) error {
	if _, err := db.Exec(`ALTER TYPE channels ADD VALUE IF NOT EXISTS 'kieapi_whatsapp';`); err != nil {
		return err
	}
	_, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS kieapi_whatsapp_accounts (
			id SERIAL PRIMARY KEY,
			created_at TIMESTAMPTZ DEFAULT NOW() NOT NULL,
			updated_at TIMESTAMPTZ DEFAULT NOW() NOT NULL,
			channel_id TEXT NOT NULL UNIQUE,
			inbox_id INT REFERENCES inboxes(id) ON DELETE SET NULL,
			name TEXT NOT NULL DEFAULT '',
			account_id TEXT NOT NULL DEFAULT '',
			phone_number TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'pending',
			login_method TEXT NOT NULL DEFAULT '',
			proxy_protocol TEXT NOT NULL DEFAULT '',
			proxy_host TEXT NOT NULL DEFAULT '',
			proxy_port INT NOT NULL DEFAULT 0,
			proxy_username TEXT NOT NULL DEFAULT '',
			login_error TEXT NOT NULL DEFAULT '',
			CONSTRAINT constraint_kieapi_whatsapp_accounts_on_name CHECK (length(name) <= 140),
			CONSTRAINT constraint_kieapi_whatsapp_accounts_on_channel_id CHECK (length(channel_id) <= 128)
		);
		CREATE UNIQUE INDEX IF NOT EXISTS index_unique_kieapi_whatsapp_accounts_on_inbox_id
			ON kieapi_whatsapp_accounts (inbox_id) WHERE inbox_id IS NOT NULL;

		CREATE TABLE IF NOT EXISTS kieapi_webhook_events (
			event_id TEXT PRIMARY KEY,
			received_at TIMESTAMPTZ DEFAULT NOW() NOT NULL
		);

		INSERT INTO settings ("key", value) VALUES
			('kieapi.base_url', '"https://kieapi.com"'::jsonb),
			('kieapi.api_key', '""'::jsonb),
			('kieapi.webhook_secret', '""'::jsonb)
		ON CONFLICT ("key") DO NOTHING;
	`)
	return err
}
