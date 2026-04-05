package sources

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestRAMSourceUpdate(t *testing.T) {
	dir := t.TempDir()
	meminfo := `MemTotal:        8000000 kB
MemFree:         2000000 kB
MemAvailable:    4000000 kB
Buffers:          500000 kB
Cached:          1500000 kB
`
	if err := os.WriteFile(filepath.Join(dir, "meminfo"), []byte(meminfo), 0644); err != nil {
		t.Fatal(err)
	}

	s := NewRAMSource(dir)
	if err := s.Update(context.Background()); err != nil {
		t.Fatalf("update: %v", err)
	}

	// used = total - available = 8000000 - 4000000 = 4000000 kB = 50%
	pct := s.percent.Value()
	if pct != 50 {
		t.Errorf("expected 50%% RAM usage, got %f", pct)
	}

	used := s.used.Value()
	expected := float64(4000000 * 1024) // kB to bytes
	if used != expected {
		t.Errorf("expected used %f, got %f", expected, used)
	}

	// total constant should be registered
	if s.totalMetric == nil {
		t.Error("expected totalMetric to be set")
	}
}

func TestRAMSourceMissingFile(t *testing.T) {
	s := NewRAMSource("/nonexistent")
	if err := s.Update(context.Background()); err == nil {
		t.Error("expected error for missing proc path")
	}
}

func TestParseMemValue(t *testing.T) {
	tests := []struct {
		line string
		want uint64
	}{
		{"MemTotal:        8000000 kB", 8000000 * 1024},
		{"MemFree:         2000000 kB", 2000000 * 1024},
		{"Bad", 0},
	}
	for _, tc := range tests {
		if got := parseMemValue(tc.line); got != tc.want {
			t.Errorf("parseMemValue(%q) = %d, want %d", tc.line, got, tc.want)
		}
	}
}
