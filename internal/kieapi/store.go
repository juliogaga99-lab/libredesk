package kieapi

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/volatiletech/null/v9"
)

type Account struct {
	ID            int         `db:"id" json:"id"`
	CreatedAt     time.Time   `db:"created_at" json:"created_at"`
	UpdatedAt     time.Time   `db:"updated_at" json:"updated_at"`
	ChannelID     string      `db:"channel_id" json:"channel_id"`
	InboxID       null.Int    `db:"inbox_id" json:"inbox_id"`
	Name          string      `db:"name" json:"name"`
	AccountID     string      `db:"account_id" json:"-"`
	PhoneNumber   string      `db:"phone_number" json:"-"`
	MaskedPhone   string      `db:"-" json:"phone_number"`
	Status        string      `db:"status" json:"status"`
	LoginMethod   string      `db:"login_method" json:"login_method"`
	ProxyProtocol string      `db:"proxy_protocol" json:"proxy_protocol"`
	ProxyHost     string      `db:"proxy_host" json:"proxy_host"`
	ProxyPort     int         `db:"proxy_port" json:"proxy_port"`
	ProxyUsername string      `db:"proxy_username" json:"proxy_username,omitempty"`
	LoginError    string      `db:"login_error" json:"login_error,omitempty"`
	InboxName     null.String `db:"inbox_name" json:"inbox_name"`
	Login         *Login      `db:"-" json:"login,omitempty"`
	ProxySummary  string      `db:"-" json:"proxy_summary"`
}

func (a *Account) fillComputed() {
	a.MaskedPhone = MaskPhone(a.PhoneNumber)
	if a.ProxyHost != "" {
		a.ProxySummary = fmt.Sprintf("%s://%s:%d", a.ProxyProtocol, a.ProxyHost, a.ProxyPort)
	}
}

type Store struct {
	db *sqlx.DB
}

func NewStore(db *sqlx.DB) *Store {
	return &Store{db: db}
}

func (s *Store) List() ([]Account, error) {
	var rows []Account
	err := s.db.Select(&rows, `
		SELECT a.*, i.name AS inbox_name
		FROM kieapi_whatsapp_accounts a
		LEFT JOIN inboxes i ON i.id = a.inbox_id AND i.deleted_at IS NULL
		ORDER BY a.id`)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i].fillComputed()
	}
	return rows, nil
}

func (s *Store) GetByChannelID(channelID string) (Account, error) {
	var row Account
	err := s.db.Get(&row, `
		SELECT a.*, i.name AS inbox_name
		FROM kieapi_whatsapp_accounts a
		LEFT JOIN inboxes i ON i.id = a.inbox_id AND i.deleted_at IS NULL
		WHERE a.channel_id = $1`, channelID)
	if err != nil {
		return Account{}, err
	}
	row.fillComputed()
	return row, nil
}

func (s *Store) GetByInboxID(inboxID int) (Account, error) {
	var row Account
	err := s.db.Get(&row, `
		SELECT a.*, i.name AS inbox_name
		FROM kieapi_whatsapp_accounts a
		LEFT JOIN inboxes i ON i.id = a.inbox_id AND i.deleted_at IS NULL
		WHERE a.inbox_id = $1`, inboxID)
	if err != nil {
		return Account{}, err
	}
	row.fillComputed()
	return row, nil
}

func (s *Store) Upsert(acc Account) (Account, error) {
	err := s.db.Get(&acc, `
		INSERT INTO kieapi_whatsapp_accounts (
			channel_id, inbox_id, name, account_id, phone_number, status, login_method,
			proxy_protocol, proxy_host, proxy_port, proxy_username, login_error
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		ON CONFLICT (channel_id) DO UPDATE SET
			inbox_id = COALESCE(EXCLUDED.inbox_id, kieapi_whatsapp_accounts.inbox_id),
			name = CASE WHEN EXCLUDED.name <> '' THEN EXCLUDED.name ELSE kieapi_whatsapp_accounts.name END,
			account_id = CASE WHEN EXCLUDED.account_id <> '' THEN EXCLUDED.account_id ELSE kieapi_whatsapp_accounts.account_id END,
			phone_number = CASE WHEN EXCLUDED.phone_number <> '' THEN EXCLUDED.phone_number ELSE kieapi_whatsapp_accounts.phone_number END,
			status = EXCLUDED.status,
			login_method = CASE WHEN EXCLUDED.login_method <> '' THEN EXCLUDED.login_method ELSE kieapi_whatsapp_accounts.login_method END,
			proxy_protocol = CASE WHEN EXCLUDED.proxy_protocol <> '' THEN EXCLUDED.proxy_protocol ELSE kieapi_whatsapp_accounts.proxy_protocol END,
			proxy_host = CASE WHEN EXCLUDED.proxy_host <> '' THEN EXCLUDED.proxy_host ELSE kieapi_whatsapp_accounts.proxy_host END,
			proxy_port = CASE WHEN EXCLUDED.proxy_port <> 0 THEN EXCLUDED.proxy_port ELSE kieapi_whatsapp_accounts.proxy_port END,
			proxy_username = CASE WHEN EXCLUDED.proxy_username <> '' THEN EXCLUDED.proxy_username ELSE kieapi_whatsapp_accounts.proxy_username END,
			login_error = EXCLUDED.login_error,
			updated_at = NOW()
		RETURNING *`,
		acc.ChannelID, acc.InboxID, acc.Name, acc.AccountID, acc.PhoneNumber, acc.Status, acc.LoginMethod,
		acc.ProxyProtocol, acc.ProxyHost, acc.ProxyPort, acc.ProxyUsername, acc.LoginError)
	if err != nil {
		return Account{}, err
	}
	acc.fillComputed()
	return acc, nil
}

func (s *Store) SetInbox(channelID string, inboxID int) error {
	_, err := s.db.Exec(`UPDATE kieapi_whatsapp_accounts SET inbox_id = $2, updated_at = NOW() WHERE channel_id = $1`, channelID, inboxID)
	return err
}

func (s *Store) UpdateStatus(channelID, status, loginError, accountID, phone string) error {
	_, err := s.db.Exec(`
		UPDATE kieapi_whatsapp_accounts SET
			status = $2,
			login_error = $3,
			account_id = CASE WHEN $4 <> '' THEN $4 ELSE account_id END,
			phone_number = CASE WHEN $5 <> '' THEN $5 ELSE phone_number END,
			updated_at = NOW()
		WHERE channel_id = $1`, channelID, status, loginError, accountID, phone)
	return err
}

func (s *Store) Delete(channelID string) error {
	_, err := s.db.Exec(`DELETE FROM kieapi_whatsapp_accounts WHERE channel_id = $1`, channelID)
	return err
}

func (s *Store) EventSeen(eventID string) (bool, error) {
	if eventID == "" {
		return false, nil
	}
	var exists bool
	err := s.db.Get(&exists, `SELECT EXISTS(SELECT 1 FROM kieapi_webhook_events WHERE event_id = $1)`, eventID)
	return exists, err
}

func (s *Store) RememberEvent(eventID string) error {
	if eventID == "" {
		return nil
	}
	_, err := s.db.Exec(`INSERT INTO kieapi_webhook_events (event_id) VALUES ($1) ON CONFLICT DO NOTHING`, eventID)
	return err
}

func PhoneFromChannel(ch Channel) string {
	if ch.AccountID != nil && *ch.AccountID != "" {
		return *ch.AccountID
	}
	return ""
}

func NameFromChannel(ch Channel, fallback string) string {
	if ch.Name != nil && *ch.Name != "" {
		return *ch.Name
	}
	if fallback != "" {
		return fallback
	}
	if phone := PhoneFromChannel(ch); phone != "" {
		return "WhatsApp " + MaskPhone(phone)
	}
	return "WhatsApp " + ch.ID
}

func LoginErrorText(ch Channel) string {
	if ch.LoginError == nil {
		return ""
	}
	if ch.LoginError.Message != "" {
		return ch.LoginError.Message
	}
	return ch.LoginError.Code
}

func AccountFromChannel(ch Channel, name, loginMethod string) Account {
	acc := Account{
		ChannelID:   ch.ID,
		Name:        NameFromChannel(ch, name),
		AccountID:   PhoneFromChannel(ch),
		PhoneNumber: PhoneFromChannel(ch),
		Status:      ch.Status,
		LoginMethod: loginMethod,
		LoginError:  LoginErrorText(ch),
		Login:       ch.Login,
	}
	if ch.Proxy != nil {
		acc.ProxyProtocol = ch.Proxy.Protocol
		acc.ProxyHost = ch.Proxy.Host
		acc.ProxyPort = ch.Proxy.Port
		if ch.Proxy.Username != nil {
			acc.ProxyUsername = *ch.Proxy.Username
		}
	}
	acc.fillComputed()
	return acc
}

func InboxConfigJSON(channelID, accountID string) json.RawMessage {
	raw, _ := json.Marshal(ConfigJSON{ChannelID: channelID, AccountID: accountID})
	return raw
}

type ConfigJSON struct {
	ChannelID string `json:"channel_id"`
	AccountID string `json:"account_id,omitempty"`
}

func IsNotFound(err error) bool {
	return err == sql.ErrNoRows
}
