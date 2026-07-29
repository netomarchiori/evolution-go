package config

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	waAdv "go.mau.fi/whatsmeow/proto/waAdv"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
)

func newConfig(t *testing.T) *Config {
	t.Helper()
	return &Config{DatabasePath: filepath.Join(t.TempDir(), "dbdata")}
}

func TestCreateDBCreatesDirectoryAndFile(t *testing.T) {
	cfg := newConfig(t)

	db, err := cfg.CreateDB()
	if err != nil {
		t.Fatalf("create db: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("sql.DB: %v", err)
	}
	defer sqlDB.Close()

	if _, err := os.Stat(filepath.Join(cfg.DatabasePath, DatabaseFile)); err != nil {
		t.Errorf("expected %s to exist: %v", DatabaseFile, err)
	}
}

// WAL is what allows reads to proceed during writes; it is persisted in the
// file header, so it can be read back on a fresh connection.
func TestCreateDBEnablesWAL(t *testing.T) {
	cfg := newConfig(t)

	db, err := cfg.CreateDB()
	if err != nil {
		t.Fatalf("create db: %v", err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()

	var mode string
	if err := db.Raw("PRAGMA journal_mode").Scan(&mode).Error; err != nil {
		t.Fatalf("read journal_mode: %v", err)
	}
	if !strings.EqualFold(mode, "wal") {
		t.Errorf("journal_mode = %q, want wal", mode)
	}
}

// SQLite has a single writer; the pool must serialize on one connection.
func TestCreateDBSerializesConnections(t *testing.T) {
	cfg := newConfig(t)

	db, err := cfg.CreateDB()
	if err != nil {
		t.Fatalf("create db: %v", err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()

	if got := sqlDB.Stats().MaxOpenConnections; got != 1 {
		t.Errorf("MaxOpenConnections = %d, want 1", got)
	}
}

func TestDSNIncludesPragmas(t *testing.T) {
	cfg := &Config{DatabasePath: "/data"}

	dsn := cfg.DSN(DatabaseFile)

	if !strings.HasPrefix(dsn, "file:/data/app.db?") {
		t.Errorf("dsn = %q, want it to point at /data/app.db", dsn)
	}
	// The modernc _pragma(...) spelling matters: mattn-style _journal_mode=
	// parameters are silently ignored by this driver.
	for _, want := range []string{"_pragma=journal_mode(WAL)", "_pragma=busy_timeout(5000)", "_pragma=synchronous(NORMAL)"} {
		if !strings.Contains(dsn, want) {
			t.Errorf("dsn %q missing %q", dsn, want)
		}
	}
}

// The default must stay relative to the working directory. An
// executable-relative default breaks `go run` (what `make dev` uses), because
// Go builds into a temp directory it deletes on exit — the license and every
// paired instance would silently vanish between restarts.
func TestDefaultDatabasePathIsWorkingDirRelative(t *testing.T) {
	got := defaultDatabasePath()

	if filepath.IsAbs(got) {
		t.Errorf("defaultDatabasePath() = %q, want a working-directory relative path", got)
	}
	if got != "dbdata" {
		t.Errorf("defaultDatabasePath() = %q, want %q", got, "dbdata")
	}
}

// The application and whatsmeow stores must stay in separate files: whatsmeow
// owns and migrates its own schema.
func TestStoreAndDatabaseAreSeparateFiles(t *testing.T) {
	if DatabaseFile == StoreFile {
		t.Fatalf("DatabaseFile and StoreFile must differ, both are %q", DatabaseFile)
	}
}

// whatsmeow's store must open against SQLite and round-trip a device. This is
// the part of pairing that can be exercised without a real WhatsApp account.
func TestWhatsmeowStoreRoundTripsDevice(t *testing.T) {
	cfg := newConfig(t)
	if err := cfg.EnsureDataDir(); err != nil {
		t.Fatalf("ensure data dir: %v", err)
	}

	ctx := context.Background()

	container, err := sqlstore.New(ctx, "sqlite", cfg.DSN(StoreFile), nil)
	if err != nil {
		t.Fatalf("open whatsmeow store: %v", err)
	}
	defer container.Close()

	device := container.NewDevice()
	if device == nil {
		t.Fatal("NewDevice returned nil")
	}

	// Pairing normally assigns the JID and the signed account identity. Supply
	// both directly so the device can be persisted and read back without a live
	// WhatsApp account; the point is that whatsmeow's SQLite schema accepts the
	// write and returns the row, not that the credentials are meaningful.
	jid := types.NewJID("5511999999999", types.DefaultUserServer)
	device.ID = &jid
	device.Account = &waAdv.ADVSignedDeviceIdentity{
		Details:             []byte("details"),
		AccountSignatureKey: make([]byte, 32),
		AccountSignature:    make([]byte, 64),
		DeviceSignature:     make([]byte, 64),
	}

	if err := container.PutDevice(ctx, device); err != nil {
		t.Fatalf("put device: %v", err)
	}

	devices, err := container.GetAllDevices(ctx)
	if err != nil {
		t.Fatalf("get all devices: %v", err)
	}
	if len(devices) != 1 {
		t.Fatalf("device count = %d, want 1", len(devices))
	}

	found, err := container.GetDevice(ctx, jid)
	if err != nil {
		t.Fatalf("get device by jid: %v", err)
	}
	if found == nil || found.ID == nil || found.ID.User != "5511999999999" {
		t.Errorf("round-tripped device = %+v, want jid user 5511999999999", found)
	}
}
