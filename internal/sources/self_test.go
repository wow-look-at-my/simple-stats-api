package sources

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
