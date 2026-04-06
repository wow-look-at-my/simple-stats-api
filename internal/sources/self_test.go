package sources

import (
	"context"
	"testing"
	"github.com/wow-look-at-my/testify/assert"
	"github.com/wow-look-at-my/testify/require"
)

func TestSelfSourceUpdate(t *testing.T) {
	s := NewSelfSource()
	require.NoError(t, s.Update(context.Background()))

	// HeapAlloc and Alloc should be non-zero after update
	assert.NotEqual(t, float64(0), s.heapAlloc.Value())

	assert.NotEqual(t, float64(0), s.alloc.Value())

}

func TestSelfSourceClose(t *testing.T) {
	s := NewSelfSource()
	assert.NoError(t, s.Close())

}
