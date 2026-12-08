package timewheel

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestArena_AllocAndFree(t *testing.T) {
	arn := newArena[string](1)

	idx1 := arn.alloc(100, "item1")
	require.NotEqual(t, NullIndex, idx1, "expected valid index, got NullIndex")

	node1 := arn.getNode(idx1)
	assert.Equal(t, int64(100), node1.expiration)
	assert.Equal(t, "item1", node1.value)

	arn.free(idx1)

	assert.Empty(t, node1.value, "expected node value to be zeroed on free")
	assert.Zero(t, node1.expiration, "expected node expiration to be zeroed on free")

	idx2 := arn.alloc(200, "item2")
	assert.Equal(t, idx1, idx2, "expected free list index to be re-used")
}

func TestArena_FreeNullIndex(t *testing.T) {
	arn := newArena[int](1)

	assert.NotPanics(t, func() {
		arn.free(NullIndex)
	})
}

func TestArena_GrowOnDemand(t *testing.T) {
	arn := newArena[int](1)
	initialChunkCount := len(arn.chunks)

	for i := range chunkSize {
		arn.alloc(int64(i), i)
	}

	require.Len(t, arn.chunks, initialChunkCount)

	extraIdx := arn.alloc(999, 999)

	assert.Len(t, arn.chunks, initialChunkCount+1)
	assert.Equal(t, int32(chunkSize), extraIdx, "expected first index of next chunk to match ChunkSize")
}

func TestArena_Shrink(t *testing.T) {
	arn := newArena[int](2)

	indices := make([]int32, chunkSize+10)
	for i := range indices {
		indices[i] = arn.alloc(int64(i), i)
	}

	require.GreaterOrEqual(t, len(arn.chunks), 2)

	for _, idx := range indices {
		if idx >= chunkSize {
			arn.free(idx)
		}
	}

	reclaimed := arn.shrink()
	assert.GreaterOrEqual(t, reclaimed, 1)
	assert.Nil(t, arn.chunks[1], "expected chunk 1 to be nil after Shrink")

	newIdx := arn.alloc(555, 555)
	assert.Equal(t, 555, arn.getNode(newIdx).value)
}

func TestArena_ReclaimMiddleChunk(t *testing.T) {
	arn := newArena[int](1)

	total := 2*chunkSize + 10
	indices := make([]int32, total)
	for i := range total {
		indices[i] = arn.alloc(int64(i), i)
	}
	require.Equal(t, 3, len(arn.chunks))

	// Free only chunk 1, keeping chunk 0 and chunk 2 alive.
	for _, idx := range indices {
		if idx >= chunkSize && idx < 2*chunkSize {
			arn.free(idx)
		}
	}

	reclaimed := arn.shrink()
	assert.Equal(t, 1, reclaimed)
	assert.Nil(t, arn.chunks[1])
	assert.Equal(t, int32(0), arn.chunkTop[1])

	// Re-allocating chunkSize nodes should fill chunk 1 again instead of growing chunk 3.
	for i := range chunkSize {
		idx := arn.alloc(int64(i), i)
		assert.GreaterOrEqual(t, idx, int32(chunkSize))
		assert.Less(t, idx, int32(2*chunkSize))
	}
	assert.Equal(t, 3, len(arn.chunks))
}

func TestArena_MultiFreeAndReuse(t *testing.T) {
	arn := newArena[int](1)

	indices := make([]int32, 10)
	for i := range indices {
		indices[i] = arn.alloc(int64(i), i*10)
	}

	arn.free(indices[2])
	arn.free(indices[7])
	arn.free(indices[4])

	assert.Equal(t, int32(7), arn.activeCount[0])
	assert.Equal(t, indices[4], arn.alloc(100, 400))
	assert.Equal(t, indices[7], arn.alloc(100, 700))
	assert.Equal(t, indices[2], arn.alloc(100, 200))
	assert.Equal(t, int32(10), arn.activeCount[0])
}

func TestArena_ChunkZeroNeverShrunk(t *testing.T) {
	arn := newArena[int](1)

	indices := make([]int32, 5)
	for i := range indices {
		indices[i] = arn.alloc(int64(i), i)
	}

	for _, idx := range indices {
		arn.free(idx)
	}

	assert.Equal(t, int32(0), arn.activeCount[0])
	assert.Equal(t, 0, arn.shrink())
	assert.NotNil(t, arn.chunks[0])
}
