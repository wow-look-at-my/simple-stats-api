package sources

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestCPUSourceUpdate(t *testing.T) {
	// Create a fake /proc/stat
	dir := t.TempDir()
	statContent := "cpu  100 0 50 800 50 0 0 0 0 0\ncpu0 100 0 50 800 50 0 0 0 0 0\n"
	if err := os.WriteFile(filepath.Join(dir, "stat"), []byte(statContent), 0644); err != nil {
		t.Fatal(err)
	}

	s := NewCPUSource(dir, 1)

	// First update: sets baseline, no value yet
	if err := s.Update(context.Background()); err != nil {
		t.Fatalf("first update: %v", err)
	}

	// Update stat with more usage
	statContent2 := "cpu  200 0 100 900 50 0 0 0 0 0\ncpu0 200 0 100 900 50 0 0 0 0 0\n"
	if err := os.WriteFile(filepath.Join(dir, "stat"), []byte(statContent2), 0644); err != nil {
		t.Fatal(err)
	}

	// Second update: should compute CPU usage
	if err := s.Update(context.Background()); err != nil {
		t.Fatalf("second update: %v", err)
	}

	val := s.percent.Value()
	if val <= 0 {
		t.Errorf("expected positive CPU percent, got %f", val)
	}
}

func TestCPUSourceMissingFile(t *testing.T) {
	s := NewCPUSource("/nonexistent", 1)
	if err := s.Update(context.Background()); err == nil {
		t.Error("expected error for missing proc path")
	}
}

func TestCPUSourceClose(t *testing.T) {
	s := NewCPUSource("/tmp", 1)
	if err := s.Close(); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}
