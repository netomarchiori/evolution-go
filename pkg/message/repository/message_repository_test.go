package message_repository

import (
	"encoding/json"
	"fmt"
	"sync"
	"testing"

	message_model "github.com/evolution-foundation/evolution-go/pkg/message/model"

	"github.com/evolution-foundation/evolution-go/pkg/internal/testdb"
)

func TestInsertMessagePreservesReferralOnStatusUpdate(t *testing.T) {
	repo := NewMessageRepository(testdb.New(t))

	referral := json.RawMessage(`{"ctwaClid":"abc123","showAdAttribution":true}`)

	initial := message_model.Message{
		MessageID: "msg-1",
		Timestamp: "2026-05-09 10:00:00",
		Status:    "Received",
		Source:    "1551999999999",
		Referral:  referral,
	}

	if err := repo.InsertMessage(initial); err != nil {
		t.Fatalf("insert initial message: %v", err)
	}

	// A later receipt carries no referral. It must update the status without
	// blanking the referral captured on the original message.
	updated := message_model.Message{
		MessageID: "msg-1",
		Timestamp: "2026-05-09 10:05:00",
		Status:    "Read",
		Source:    "1551999999999",
	}

	if err := repo.InsertMessage(updated); err != nil {
		t.Fatalf("insert updated message: %v", err)
	}

	stored, err := repo.GetMessageByID("msg-1")
	if err != nil {
		t.Fatalf("read back message: %v", err)
	}
	if stored == nil {
		t.Fatal("expected message to exist after upsert")
	}

	if stored.Status != "Read" {
		t.Errorf("status = %q, want %q", stored.Status, "Read")
	}
	if stored.Timestamp != "2026-05-09 10:05:00" {
		t.Errorf("timestamp = %q, want %q", stored.Timestamp, "2026-05-09 10:05:00")
	}
	if len(stored.Referral) == 0 {
		t.Fatal("referral was blanked by the status-only update")
	}

	// Referral used to be a jsonb column; on SQLite it round-trips as bytes, so
	// assert it comes back as valid JSON with the original contents.
	var got map[string]any
	if err := json.Unmarshal(stored.Referral, &got); err != nil {
		t.Fatalf("stored referral is not valid JSON (%q): %v", stored.Referral, err)
	}
	if got["ctwaClid"] != "abc123" {
		t.Errorf("ctwaClid = %v, want abc123", got["ctwaClid"])
	}
	if got["showAdAttribution"] != true {
		t.Errorf("showAdAttribution = %v, want true", got["showAdAttribution"])
	}
}

// The upsert must not create a second row for the same message_id.
func TestInsertMessageUpsertsRatherThanDuplicating(t *testing.T) {
	db := testdb.New(t)
	repo := NewMessageRepository(db)

	for i := 0; i < 3; i++ {
		msg := message_model.Message{
			MessageID: "msg-dup",
			Timestamp: fmt.Sprintf("2026-05-09 10:0%d:00", i),
			Status:    "Received",
			Source:    "5511",
		}
		if err := repo.InsertMessage(msg); err != nil {
			t.Fatalf("insert %d: %v", i, err)
		}
	}

	var count int64
	if err := db.Model(&message_model.Message{}).Where("message_id = ?", "msg-dup").Count(&count).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 1 {
		t.Errorf("row count = %d, want 1", count)
	}
}

// Timestamp is stored as a zero-padded string, which is the reason ordering by
// it lexicographically yields the newest message.
func TestGetLatestMessageIDOrdersByTimestamp(t *testing.T) {
	repo := NewMessageRepository(testdb.New(t))

	for i, ts := range []string{"2026-05-09 09:00:00", "2026-05-09 11:30:00", "2026-05-09 10:15:00"} {
		if err := repo.InsertMessage(message_model.Message{
			MessageID: fmt.Sprintf("msg-%d", i),
			Timestamp: ts,
			Status:    "Received",
			Source:    "5511",
		}); err != nil {
			t.Fatalf("insert %d: %v", i, err)
		}
	}

	id, ts, err := repo.GetLatestMessageID("5511")
	if err != nil {
		t.Fatalf("get latest: %v", err)
	}
	if id != "msg-1" || ts != "2026-05-09 11:30:00" {
		t.Errorf("latest = (%q, %q), want (msg-1, 2026-05-09 11:30:00)", id, ts)
	}
}

func TestGetMessageByIDReturnsNilWhenAbsent(t *testing.T) {
	repo := NewMessageRepository(testdb.New(t))

	msg, err := repo.GetMessageByID("nope")
	if err != nil {
		t.Fatalf("expected nil error for missing message, got %v", err)
	}
	if msg != nil {
		t.Errorf("expected nil message, got %+v", msg)
	}
}

// SQLite serializes writers. The event path persists messages from one
// goroutine per message, so concurrent writes must queue rather than fail with
// SQLITE_BUSY / "database is locked".
func TestInsertMessageUnderConcurrency(t *testing.T) {
	db := testdb.New(t)
	repo := NewMessageRepository(db)

	const writers = 200

	var wg sync.WaitGroup
	errs := make(chan error, writers)

	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			err := repo.InsertMessage(message_model.Message{
				MessageID: fmt.Sprintf("concurrent-%d", i),
				Timestamp: "2026-05-09 10:00:00",
				Status:    "Received",
				Source:    "5511",
			})
			if err != nil {
				errs <- err
			}
		}(i)
	}

	wg.Wait()
	close(errs)

	for err := range errs {
		t.Errorf("concurrent insert failed: %v", err)
	}

	var count int64
	if err := db.Model(&message_model.Message{}).Count(&count).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != writers {
		t.Errorf("row count = %d, want %d", count, writers)
	}
}
