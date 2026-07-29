package message_model

import (
	"encoding/json"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Message struct {
	Id        string          `json:"id" gorm:"primaryKey"`
	MessageID string          `json:"message_id" gorm:"unique"`
	Timestamp string          `json:"timestamp"`
	Status    string          `json:"status"`
	Source    string          `json:"source" gorm:"index"`
	Referral  json.RawMessage `json:"referral,omitempty"`
}

func (m *Message) BeforeCreate(tx *gorm.DB) (err error) {
	m.Id = uuid.New().String()
	return
}
