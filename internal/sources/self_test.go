package sources

import (
	"context"
	"testing"

	"github.com/wow-look-at-my/testify/assert"
	"github.com/wow-look-at-my/testify/require"
)

func TestSelfSourceUpdate(t *testing.T) {
	s := NewSelfSource(testRegistry())
	require.NoError(t, s.Update(context.Background()))

	assert.Greater(t, s.heapAlloc.Value(), float64(0))
	assert.Greater(t, s.sys.Value(), float64(0))
	assert.Greater(t, s.goroutines.Value(), float64(0))
}

func TestSelfSourceClose(t *testing.T) {
	assert.NoError(t, NewSelfSource(testRegistry()).Close())
}
