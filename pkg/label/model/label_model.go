package label_model

import (
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Label is a WhatsApp label synced from an instance.
//
// (instance_id, label_id) is unique: it is the natural key the sync upsert
// conflicts on, and without the index concurrent LabelEdit events could insert
// duplicate rows for the same label.
type Label struct {
	Id           string `json:"id" gorm:"primaryKey"`
	InstanceID   string `json:"instance_id" gorm:"index;uniqueIndex:idx_labels_instance_label"`
	LabelID      string `json:"label_id" gorm:"uniqueIndex:idx_labels_instance_label"`
	LabelName    string `json:"label_name"`
	LabelColor   string `json:"label_color"`
	PredefinedId string `json:"predefined_id"`
}

func (m *Label) BeforeCreate(tx *gorm.DB) (err error) {
	m.Id = uuid.New().String()
	return
}
