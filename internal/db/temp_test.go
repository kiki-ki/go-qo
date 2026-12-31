package db_test

import (
	"os"
	"strings"
	"testing"

	"github.com/kiki-ki/go-qo/internal/db"
	"github.com/kiki-ki/go-qo/internal/testutil"
)

func TestNewTemp_DiskBackedPragmasAndCleanup(t *testing.T) {
	database, err := db.NewTemp()
	if err != nil {
		t.Fatalf("NewTemp() error = %v", err)
	}

	var seq int
	var name, path string
	if err := database.QueryRow("PRAGMA database_list").Scan(&seq, &name, &path); err != nil {
		t.Fatalf("PRAGMA database_list failed: %v", err)
	}
	if path == "" || path == ":memory:" {
		t.Fatalf("expected a temporary file path, got %q", path)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("temporary database file missing: %v", err)
	}

	var journalMode string
	if err := database.QueryRow("PRAGMA journal_mode").Scan(&journalMode); err != nil {
		t.Fatalf("PRAGMA journal_mode failed: %v", err)
	}
	if !strings.EqualFold(journalMode, "off") {
		t.Errorf("journal_mode = %q, want off", journalMode)
	}
	var synchronous int
	if err := database.QueryRow("PRAGMA synchronous").Scan(&synchronous); err != nil {
		t.Fatalf("PRAGMA synchronous failed: %v", err)
	}
	if synchronous != 0 {
		t.Errorf("synchronous = %d, want 0", synchronous)
	}
	var tempStore int
	if err := database.QueryRow("PRAGMA temp_store").Scan(&tempStore); err != nil {
		t.Fatalf("PRAGMA temp_store failed: %v", err)
	}
	if tempStore != 1 {
		t.Errorf("temp_store = %d, want 1 (FILE)", tempStore)
	}

	if _, err := database.Exec("CREATE TABLE t (id INTEGER)"); err != nil {
		t.Fatalf("CREATE TABLE failed: %v", err)
	}
	if _, err := database.Exec("INSERT INTO t VALUES (1)"); err != nil {
		t.Fatalf("INSERT failed: %v", err)
	}

	// Simulate leftover sidecar files to make sure Close removes them too.
	for _, suffix := range []string{"-journal", "-wal", "-shm"} {
		if err := os.WriteFile(path+suffix, []byte("sidecar"), 0o644); err != nil {
			t.Fatalf("failed to create sidecar: %v", err)
		}
	}

	if err := database.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	for _, suffix := range []string{"", "-journal", "-wal", "-shm"} {
		if _, err := os.Stat(path + suffix); !os.IsNotExist(err) {
			t.Errorf("%s still exists after Close (err = %v)", path+suffix, err)
		}
	}
	if err := database.Close(); err != nil {
		t.Errorf("second Close() error = %v", err)
	}
}

func TestNew_RemainsInMemory(t *testing.T) {
	database, err := db.New()
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	testutil.CloseDB(t, database)

	var seq int
	var name, path string
	if err := database.QueryRow("PRAGMA database_list").Scan(&seq, &name, &path); err != nil {
		t.Fatalf("PRAGMA database_list failed: %v", err)
	}
	if path != "" {
		t.Errorf("in-memory database path = %q, want empty", path)
	}
}
