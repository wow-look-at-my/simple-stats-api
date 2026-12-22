package sources

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/wow-look-at-my/simple-stats-api/internal/metrics"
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

func TestManagerLogsAFailureThatStaysOneTime(t *testing.T) {
	var lines []string
	mgr := NewManager(metrics.NewRegistry(metrics.Config{Interval: time.Second, HistorySize: 5, Logf: func(format string, args ...any) {
		lines = append(lines, fmt.Sprintf(format, args...))
	}}))
	s := &mockSource{}
	mgr.Register(s)
	one, two := errors.New("one"), errors.New("two")
	for _, err := range []error{nil, one, one, one, two, nil, nil, one} {
		s.updateErr = err
		mgr.Tick(context.Background())
	}
	assert.Equal(t, []string{
		"Source update failed: one", "Source update failed: two", "Source update works again after: two", "Source update failed: one",
	}, lines)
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
