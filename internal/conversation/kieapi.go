package conversation

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/abhinavxd/libredesk/internal/conversation/models"
	"github.com/abhinavxd/libredesk/internal/envelope"
)

// ProcessIncomingKieAPIMessage inserts an inbound KieAPI WhatsApp message without Meta's 24h window.
func (m *Manager) ProcessIncomingKieAPIMessage(msg models.Message, isNewConversation bool) (models.Message, error) {
	if err := m.uploadMessageAttachments(&msg); err != nil {
		return models.Message{}, fmt.Errorf("uploading kieapi attachments: %w", err)
	}
	if err := m.InsertMessage(&msg); err != nil {
		return models.Message{}, err
	}
	if err := m.ProcessIncomingMessageHooks(msg, isNewConversation); err != nil {
		m.lo.Error("error processing incoming kieapi message hooks", "conversation_uuid", msg.ConversationUUID, "error", err)
	}
	return msg, nil
}

// ApplyKieAPIMessageStatus updates delivery status for a previously sent KieAPI message.
func (m *Manager) ApplyKieAPIMessageStatus(sourceID, status string) error {
	if sourceID == "" {
		return nil
	}
	var uuid string
	err := m.db.Get(&uuid, `SELECT uuid FROM conversation_messages WHERE source_id = $1 LIMIT 1`, sourceID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		m.lo.Error("error looking up kieapi message by source id", "source_id", sourceID, "error", err)
		return envelope.NewError(envelope.GeneralError, m.i18n.T("globals.messages.somethingWentWrong"), nil)
	}
	msg := models.Message{UUID: uuid}
	return m.UpdateMessageStatus(&msg, status)
}
