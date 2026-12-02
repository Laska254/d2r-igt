package timer

import (
	"os"
	"path/filepath"
	"testing"
)

// A temporary file that cannot be created is a failed write, and no state
// file appears.
func TestStateFileWriteFailsWhenTheTemporaryFileCannotBeCreated(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing", "state")
	f := NewStateFile(path, nil)
	if err := f.write(false, 0); err == nil {
		t.Error("write error = nil, want one")
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("state file exists after a failed write")
	}
}

// A failed rename leaves neither a state file nor a temporary file behind.
func TestStateFileWriteRemovesTheTemporaryFileWhenTheRenameFails(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state")
	if err := os.MkdirAll(filepath.Join(path, "occupied"), 0o755); err != nil {
		t.Fatal(err)
	}
	f := NewStateFile(path, nil)
	if err := f.write(false, 0); err == nil {
		t.Error("write error = nil, want one")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "state" {
		t.Errorf("folder holds %v, want only the state folder", entries)
	}
}
