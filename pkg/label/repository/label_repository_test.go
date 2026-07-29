package label_repository

import (
	"fmt"
	"sync"
	"testing"

	"github.com/evolution-foundation/evolution-go/pkg/internal/testdb"
	label_model "github.com/evolution-foundation/evolution-go/pkg/label/model"
)

func TestUpsertLabelUpdatesInPlace(t *testing.T) {
	db := testdb.New(t)
	repo := NewLabelRepository(db)

	label := label_model.Label{
		InstanceID: "instance-1",
		LabelID:    "7",
		LabelName:  "Cliente VIP",
		LabelColor: "3",
	}

	if err := repo.UpsertLabel(label); err != nil {
		t.Fatalf("first upsert: %v", err)
	}

	renamed := label
	renamed.LabelName = "Cliente Premium"
	renamed.LabelColor = "9"
	if err := repo.UpsertLabel(renamed); err != nil {
		t.Fatalf("second upsert: %v", err)
	}

	labels, err := repo.GetAllLabelsByInstanceID("instance-1")
	if err != nil {
		t.Fatalf("list labels: %v", err)
	}

	if len(labels) != 1 {
		t.Fatalf("label count = %d, want 1", len(labels))
	}
	if labels[0].LabelName != "Cliente Premium" {
		t.Errorf("name = %q, want Cliente Premium", labels[0].LabelName)
	}
	if labels[0].LabelColor != "9" {
		t.Errorf("color = %q, want 9", labels[0].LabelColor)
	}
}

// The same label_id under a different instance is a distinct row.
func TestUpsertLabelScopedByInstance(t *testing.T) {
	repo := NewLabelRepository(testdb.New(t))

	for _, instance := range []string{"instance-1", "instance-2"} {
		err := repo.UpsertLabel(label_model.Label{
			InstanceID: instance,
			LabelID:    "7",
			LabelName:  "Shared name",
		})
		if err != nil {
			t.Fatalf("upsert for %s: %v", instance, err)
		}
	}

	for _, instance := range []string{"instance-1", "instance-2"} {
		labels, err := repo.GetAllLabelsByInstanceID(instance)
		if err != nil {
			t.Fatalf("list for %s: %v", instance, err)
		}
		if len(labels) != 1 {
			t.Errorf("%s label count = %d, want 1", instance, len(labels))
		}
	}
}

// Concurrent LabelEdit events for the same label previously raced through a
// read-then-write and could insert duplicates. The unique index plus an atomic
// upsert must collapse them to a single row.
func TestUpsertLabelConcurrentlyDoesNotDuplicate(t *testing.T) {
	db := testdb.New(t)
	repo := NewLabelRepository(db)

	const writers = 50

	var wg sync.WaitGroup
	errs := make(chan error, writers)

	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			err := repo.UpsertLabel(label_model.Label{
				InstanceID: "instance-1",
				LabelID:    "7",
				LabelName:  fmt.Sprintf("name-%d", i),
			})
			if err != nil {
				errs <- err
			}
		}(i)
	}

	wg.Wait()
	close(errs)

	for err := range errs {
		t.Errorf("concurrent upsert failed: %v", err)
	}

	var count int64
	if err := db.Model(&label_model.Label{}).Count(&count).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 1 {
		t.Errorf("row count = %d, want 1", count)
	}
}
