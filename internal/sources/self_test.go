package sources

import (
	"context"
	"testing"
)

func TestSelfSourceUpdate(t *testing.T) {
	s := NewSelfSource()
	if err := s.Update(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// HeapAlloc and Alloc should be non-zero after update
	if s.heapAlloc.Value() == 0 {
		t.Error("expected non-zero heap_alloc")
	}
	if s.alloc.Value() == 0 {
		t.Error("expected non-zero alloc")
	}
}

func TestSelfSourceClose(t *testing.T) {
	s := NewSelfSource()
	if err := s.Close(); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}
