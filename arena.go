package timewheel

const (
	chunkShift = 16
	chunkSize  = 1 << chunkShift // 65,536 elements per slab
	chunkMask  = chunkSize - 1
)

type (
	arena[T any] struct {
		chunks        [][]node[T]
		chunkFreeHead []uint32
		activeCount   []uint32
		chunkTop      []uint32
	}

	node[T any] struct {
		expiration int64
		value      T
		next       uint32
		prev       uint32
	}
)

func newArena[T any](initialChunks int) *arena[T] {
	if initialChunks <= 0 {
		initialChunks = 1
	}

	a := &arena[T]{
		chunks:        make([][]node[T], 0, initialChunks),
		activeCount:   make([]uint32, 0, initialChunks),
		chunkFreeHead: make([]uint32, 0, initialChunks),
		chunkTop:      make([]uint32, 0, initialChunks),
	}

	for i := 0; i < initialChunks; i++ {
		a.grow()
	}

	a.chunkTop[0] = 1

	return a
}

func (a *arena[T]) makeChunk() []node[T] {
	return make([]node[T], chunkSize)
}

func (a *arena[T]) grow() {
	a.chunks = append(a.chunks, a.makeChunk())
	a.activeCount = append(a.activeCount, 0)
	a.chunkFreeHead = append(a.chunkFreeHead, NullIndex)
	a.chunkTop = append(a.chunkTop, 0)
}

func (a *arena[T]) getNode(idx uint32) *node[T] {
	return &a.chunks[idx>>chunkShift][idx&chunkMask]
}

func (a *arena[T]) alloc(expiration int64, value T) uint32 {
	for chunkIdx, head := range a.chunkFreeHead {
		if head == NullIndex {
			continue
		}

		n := a.getNode(head)
		a.chunkFreeHead[chunkIdx] = n.next
		a.activeCount[chunkIdx]++

		n.expiration = expiration
		n.value = value
		n.next = NullIndex
		n.prev = NullIndex

		return head
	}

	for chunkIdx, top := range a.chunkTop {
		if top >= chunkSize {
			continue
		}

		if a.chunks[chunkIdx] == nil {
			a.chunks[chunkIdx] = a.makeChunk()
		}

		idx := (uint32(chunkIdx) << chunkShift) | top
		a.chunkTop[chunkIdx] = top + 1
		a.activeCount[chunkIdx]++

		n := a.getNode(idx)
		n.expiration = expiration
		n.value = value
		n.next = NullIndex
		n.prev = NullIndex

		return idx
	}

	chunkIdx := uint32(len(a.chunks))
	a.grow()

	idx := chunkIdx << chunkShift
	a.chunkTop[chunkIdx] = 1
	a.activeCount[chunkIdx] = 1

	n := a.getNode(idx)
	n.expiration = expiration
	n.value = value
	n.next = NullIndex
	n.prev = NullIndex

	return idx
}

func (a *arena[T]) free(idx uint32) {
	if idx == NullIndex {
		return
	}

	chunkIdx := idx >> chunkShift
	n := a.getNode(idx)

	var zero T
	n.value = zero
	n.expiration = 0
	n.prev = NullIndex
	n.next = a.chunkFreeHead[chunkIdx]

	a.chunkFreeHead[chunkIdx] = idx
	a.activeCount[chunkIdx]--
}

func (a *arena[T]) shrink() int {
	reclaimed := 0

	for i := 1; i < len(a.chunks); i++ {
		if a.activeCount[i] == 0 && a.chunks[i] != nil {
			a.chunks[i] = nil
			a.chunkFreeHead[i] = NullIndex
			reclaimed++
		}
	}

	return reclaimed
}
