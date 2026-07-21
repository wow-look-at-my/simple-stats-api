package sources

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/wow-look-at-my/testify/assert"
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
	mgr := NewManager(testRegistry())
	s1, s2 := &mockSource{}, &mockSource{}
	mgr.Register(s1)
	mgr.Register(s2)

	mgr.Tick(context.Background())
	assert.Equal(t, int32(1), s1.updateCount.Load())
	assert.Equal(t, int32(1), s2.updateCount.Load())
}

func TestManagerTickHandlesErrors(t *testing.T) {
	mgr := NewManager(testRegistry())
	s := &mockSource{updateErr: errors.New("fail")}
	mgr.Register(s)

	mgr.Tick(context.Background()) // should not panic
	assert.Equal(t, int32(1), s.updateCount.Load())
}

func TestManagerTickSetsSampleTime(t *testing.T) {
	reg := testRegistry()
	mgr := NewManager(reg)
	mgr.Register(&mockSource{})
	mgr.Tick(context.Background())
	assert.NotNil(t, reg.LastSampleTime())
}

func TestManagerClose(t *testing.T) {
	mgr := NewManager(testRegistry())
	s1 := &mockSource{}
	s2 := &mockSource{closeErr: errors.New("close fail")}
	mgr.Register(s1)
	mgr.Register(s2)

	assert.Error(t, mgr.Close())
	assert.Equal(t, int32(1), s1.closeCount.Load())
	assert.Equal(t, int32(1), s2.closeCount.Load())
}

func TestManagerRunContextCancel(t *testing.T) {
	mgr := NewManager(testRegistry())
	s := &mockSource{}
	mgr.Register(s)

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel immediately
	mgr.Run(ctx)

	assert.GreaterOrEqual(t, s.updateCount.Load(), int32(1))
}
