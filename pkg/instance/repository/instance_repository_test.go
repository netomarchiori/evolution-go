package instance_repository

import (
	"testing"

	"github.com/evolution-foundation/evolution-go/pkg/internal/testdb"
	instance_model "github.com/evolution-foundation/evolution-go/pkg/instance/model"
	label_model "github.com/evolution-foundation/evolution-go/pkg/label/model"
	message_model "github.com/evolution-foundation/evolution-go/pkg/message/model"
	"gorm.io/gorm"
)

func newRepo(t *testing.T) (InstanceRepository, *gorm.DB) {
	t.Helper()
	db := testdb.New(t)
	return NewInstanceRepository(db), db
}

func TestCreateAssignsUUID(t *testing.T) {
	repo, _ := newRepo(t)

	created, err := repo.Create(instance_model.Instance{Name: "vendas", Token: "tok-1"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	if len(created.Id) != 36 {
		t.Errorf("id = %q, want a 36-char uuid from the BeforeCreate hook", created.Id)
	}

	found, err := repo.GetInstanceByName("vendas")
	if err != nil {
		t.Fatalf("get by name: %v", err)
	}
	if found.Id != created.Id {
		t.Errorf("id = %q, want %q", found.Id, created.Id)
	}
}

func TestUpdateConnectedWritesBothColumns(t *testing.T) {
	repo, _ := newRepo(t)

	created, err := repo.Create(instance_model.Instance{Name: "suporte", Token: "tok-2"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	if err := repo.UpdateConnected(created.Id, true, ""); err != nil {
		t.Fatalf("mark connected: %v", err)
	}
	if err := repo.UpdateConnected(created.Id, false, "socket closed"); err != nil {
		t.Fatalf("mark disconnected: %v", err)
	}

	found, err := repo.GetInstanceByID(created.Id)
	if err != nil {
		t.Fatalf("get by id: %v", err)
	}
	if found.Connected {
		t.Error("connected = true, want false")
	}
	if found.DisconnectReason != "socket closed" {
		t.Errorf("disconnect reason = %q, want %q", found.DisconnectReason, "socket closed")
	}
}

// Delete runs labels, messages and the instance itself in one transaction.
func TestDeleteRemovesAssociatedRows(t *testing.T) {
	repo, db := newRepo(t)

	created, err := repo.Create(instance_model.Instance{Name: "vendas", Token: "tok-3"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	if err := db.Create(&label_model.Label{InstanceID: created.Id, LabelID: "1", LabelName: "VIP"}).Error; err != nil {
		t.Fatalf("seed label: %v", err)
	}
	// Messages are associated by source, matching the repository's own query.
	if err := db.Create(&message_model.Message{MessageID: "m-1", Source: created.Id}).Error; err != nil {
		t.Fatalf("seed message: %v", err)
	}

	// A second instance's rows must survive.
	other, err := repo.Create(instance_model.Instance{Name: "outro", Token: "tok-4"})
	if err != nil {
		t.Fatalf("create other: %v", err)
	}
	if err := db.Create(&label_model.Label{InstanceID: other.Id, LabelID: "1", LabelName: "Keep"}).Error; err != nil {
		t.Fatalf("seed other label: %v", err)
	}

	if err := repo.Delete(created.Id); err != nil {
		t.Fatalf("delete: %v", err)
	}

	var labels, messages, instances int64
	db.Model(&label_model.Label{}).Count(&labels)
	db.Model(&message_model.Message{}).Count(&messages)
	db.Model(&instance_model.Instance{}).Count(&instances)

	if labels != 1 {
		t.Errorf("labels remaining = %d, want 1 (the other instance's)", labels)
	}
	if messages != 0 {
		t.Errorf("messages remaining = %d, want 0", messages)
	}
	if instances != 1 {
		t.Errorf("instances remaining = %d, want 1", instances)
	}
}

func TestGetInstanceByIDRejectsMalformedUUID(t *testing.T) {
	repo, _ := newRepo(t)

	if _, err := repo.GetInstanceByID("not-a-uuid"); err == nil {
		t.Error("expected an error for a malformed uuid")
	}
}

func TestAdvancedSettingsRoundTrip(t *testing.T) {
	repo, _ := newRepo(t)

	created, err := repo.Create(instance_model.Instance{Name: "vendas", Token: "tok-5"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	want := &instance_model.AdvancedSettings{
		AlwaysOnline:  true,
		RejectCall:    true,
		MsgRejectCall: "busy",
		ReadMessages:  true,
		IgnoreGroups:  false,
		IgnoreStatus:  true,
	}

	if err := repo.UpdateAdvancedSettings(created.Id, want); err != nil {
		t.Fatalf("update settings: %v", err)
	}

	got, err := repo.GetAdvancedSettings(created.Id)
	if err != nil {
		t.Fatalf("get settings: %v", err)
	}
	if *got != *want {
		t.Errorf("settings = %+v, want %+v", *got, *want)
	}
}
