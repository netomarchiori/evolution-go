// Package testdb provides a real SQLite database for repository tests.
//
// Tests run against an actual database rather than a mock so they assert on
// stored row state instead of on generated SQL text. Assertions about SQL
// strings are dialect-specific and break on quoting alone; assertions about
// what ended up in the table survive a change of driver.
package testdb

import (
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	instance_model "github.com/evolution-foundation/evolution-go/pkg/instance/model"
	label_model "github.com/evolution-foundation/evolution-go/pkg/label/model"
	message_model "github.com/evolution-foundation/evolution-go/pkg/message/model"
	poll_model "github.com/evolution-foundation/evolution-go/pkg/poll/model"
)

// Pragmas mirrors the DSN options the application uses in production, so tests
// exercise the same WAL and busy_timeout behavior as a running server.
const Pragmas = "_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"

// New opens a temporary SQLite database, migrates the application schema, and
// returns a handle. The file lives in the test's temp dir and is removed with
// it. The connection limit matches config.CreateDB so write serialization
// behaves the same way it does in production.
func New(t *testing.T) *gorm.DB {
	t.Helper()

	dsn := "file:" + t.TempDir() + "/test.db?" + Pragmas

	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite test db: %v", err)
	}

	if err := db.AutoMigrate(
		&instance_model.Instance{},
		&message_model.Message{},
		&label_model.Label{},
		&poll_model.PollVote{},
	); err != nil {
		t.Fatalf("migrate test db: %v", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get sql.DB: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)

	t.Cleanup(func() { _ = sqlDB.Close() })

	return db
}
