package sources

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"github.com/wow-look-at-my/testify/assert"
)

type mockSource struct {
	updateCount	atomic.Int32
	closeCount	atomic.Int32
	updateErr	error
	closeErr	error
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

	assert.Equal(t, int32(1), s1.updateCount.Load())

	assert.Equal(t, int32(1), s2.updateCount.Load())

}

func TestManagerTickHandlesErrors(t *testing.T) {
	mgr := NewManager()
	s := &mockSource{updateErr: errors.New("fail")}
	mgr.Register(s)

	// Should not panic
	mgr.Tick(context.Background())

	assert.Equal(t, int32(1), s.updateCount.Load())

}

func TestManagerClose(t *testing.T) {
	mgr := NewManager()
	s1 := &mockSource{}
	s2 := &mockSource{closeErr: errors.New("close fail")}
	mgr.Register(s1)
	mgr.Register(s2)

	err := mgr.Close()
	assert.NotNil(t, err)

	assert.Equal(t, int32(1), s1.closeCount.Load())

	assert.Equal(t, int32(1), s2.closeCount.Load())

}

func TestManagerRunContextCancel(t *testing.T) {
	mgr := NewManager()
	s := &mockSource{}
	mgr.Register(s)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()	// cancel immediately

	mgr.Run(ctx)	// should return promptly

	// At least the initial tick should have run
	assert.GreaterOrEqual(t, s.updateCount.Load(), int32(1))

}
