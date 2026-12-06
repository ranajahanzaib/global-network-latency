package archive

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnsureCapacityAllowsMissingArchive(t *testing.T) {
	if err := EnsureCapacity(filepath.Join(t.TempDir(), "raw"), 10, 100); err != nil {
		t.Fatal(err)
	}
}

func TestEnsureCapacityCountsExistingRawFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "snapshot"), []byte("12345"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := EnsureCapacity(dir, 95, 100); err != nil {
		t.Fatalf("expected exact cap to fit: %v", err)
	}
	if err := EnsureCapacity(dir, 96, 100); err == nil {
		t.Fatal("expected cap overflow error")
	}
}
