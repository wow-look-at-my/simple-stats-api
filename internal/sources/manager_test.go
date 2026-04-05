package sources

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
)

type mockSource struct {
	updateCount atomic.Int32
	closeCount  atomic.Int32
	updateErr   error
	closeErr    error
}

func (m *mockSource) Update(ctx context.Context) error {
	m.updateCount.Add(1)
	return m.updateErr
}

func (m *mockSource) Close() error {
	m.closeCount.Add(1)
	return m.closeErr
}

func TestManagerRegisterAndTick(t *testing.T) {
	mgr := NewManager()
	s1 := &mockSource{}
	s2 := &mockSource{}
	mgr.Register(s1)
	mgr.Register(s2)

	mgr.Tick(context.Background())

	if s1.updateCount.Load() != 1 {
		t.Errorf("expected s1 update count 1, got %d", s1.updateCount.Load())
	}
	if s2.updateCount.Load() != 1 {
		t.Errorf("expected s2 update count 1, got %d", s2.updateCount.Load())
	}
}

func TestManagerTickHandlesErrors(t *testing.T) {
	mgr := NewManager()
	s := &mockSource{updateErr: errors.New("fail")}
	mgr.Register(s)

	// Should not panic
	mgr.Tick(context.Background())

	if s.updateCount.Load() != 1 {
		t.Errorf("expected update count 1, got %d", s.updateCount.Load())
	}
}

func TestManagerClose(t *testing.T) {
	mgr := NewManager()
	s1 := &mockSource{}
	s2 := &mockSource{closeErr: errors.New("close fail")}
	mgr.Register(s1)
	mgr.Register(s2)

	err := mgr.Close()
	if err == nil {
		t.Error("expected error from Close")
	}

	if s1.closeCount.Load() != 1 {
		t.Errorf("expected s1 close count 1, got %d", s1.closeCount.Load())
	}
	if s2.closeCount.Load() != 1 {
		t.Errorf("expected s2 close count 1, got %d", s2.closeCount.Load())
	}
}

func TestManagerRunContextCancel(t *testing.T) {
	mgr := NewManager()
	s := &mockSource{}
	mgr.Register(s)

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel immediately

	mgr.Run(ctx) // should return promptly

	// At least the initial tick should have run
	if s.updateCount.Load() < 1 {
		t.Error("expected at least 1 update from initial tick")
	}
}
