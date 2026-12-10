package timewheel

import (
	"sync"
	"time"
)

type TimingWheel[T any] struct {
	tick        int64
	size        int64
	interval    int64
	currentTime int64
	buckets     []bucket[T]
	overflow    *TimingWheel[T]
	arena       *arena[T]
	mu          sync.Mutex
}

func NewTimingWheel[T any](tick time.Duration, size int64, start time.Time) *TimingWheel[T] {
	return newWithArena[T](tick.Nanoseconds(), size, start.UnixNano(), newArena[T](1))
}

func newWithArena[T any](tickNs int64, size int64, startNs int64, a *arena[T]) *TimingWheel[T] {
	buckets := make([]bucket[T], size)
	for i := range size {
		buckets[i] = bucket[T]{
			head: NullIndex,
			tail: NullIndex,
		}
	}

	return &TimingWheel[T]{
		tick:        tickNs,
		size:        size,
		interval:    tickNs * size,
		currentTime: startNs - (startNs % tickNs),
		buckets:     buckets,
		arena:       a,
	}
}

func (tw *TimingWheel[T]) Add(expiration int64, value T) int32 {
	tw.mu.Lock()
	defer tw.mu.Unlock()

	return tw.add(expiration, value)
}

func (tw *TimingWheel[T]) Remove(nodeIdx int32) bool {
	if nodeIdx == NullIndex {
		return false
	}

	tw.mu.Lock()
	defer tw.mu.Unlock()

	return tw.remove(nodeIdx)
}

func (tw *TimingWheel[T]) Replace(nodeIdx int32, expiration int64, value T) int32 {
	tw.mu.Lock()
	defer tw.mu.Unlock()

	return tw.replace(nodeIdx, expiration, value)
}

func (tw *TimingWheel[T]) AdvanceClock(targetTime time.Time) []T {
	tw.mu.Lock()
	defer tw.mu.Unlock()

	return tw.advanceClock(targetTime.UnixNano(), tw)
}

func (tw *TimingWheel[T]) Shrink() int {
	tw.mu.Lock()
	defer tw.mu.Unlock()

	return tw.arena.shrink()
}

func (tw *TimingWheel[T]) add(expiration int64, value T) int32 {
	if expiration < tw.currentTime+tw.tick {
		return NullIndex
	}

	if expiration < tw.currentTime+tw.interval {
		idx := (expiration / tw.tick) % tw.size
		nodeIdx := tw.arena.alloc(expiration, value)
		tw.buckets[idx].add(tw.arena, nodeIdx)

		return nodeIdx
	}

	if tw.overflow == nil {
		tw.overflow = newWithArena[T](tw.interval, tw.size, tw.currentTime, tw.arena)
	}

	return tw.overflow.add(expiration, value)
}

func (tw *TimingWheel[T]) reinsert(nodeIdx int32) {
	n := tw.arena.getNode(nodeIdx)
	n.next = NullIndex
	n.prev = NullIndex

	if n.expiration < tw.currentTime+tw.interval {
		idx := (n.expiration / tw.tick) % tw.size
		tw.buckets[idx].add(tw.arena, nodeIdx)

		return
	}

	if tw.overflow == nil {
		tw.overflow = newWithArena[T](tw.interval, tw.size, tw.currentTime, tw.arena)
	}

	tw.overflow.reinsert(nodeIdx)
}

func (tw *TimingWheel[T]) replace(nodeIdx int32, expiration int64, value T) int32 {
	if nodeIdx == NullIndex || !tw.unlink(nodeIdx) {
		return tw.add(expiration, value)
	}

	if expiration < tw.currentTime+tw.tick {
		tw.arena.free(nodeIdx)

		return NullIndex
	}

	n := tw.arena.getNode(nodeIdx)
	n.expiration = expiration
	n.value = value
	tw.reinsert(nodeIdx)

	return nodeIdx
}

func (tw *TimingWheel[T]) remove(nodeIdx int32) bool {
	if tw.unlink(nodeIdx) {
		tw.arena.free(nodeIdx)

		return true
	}

	return false
}

func (tw *TimingWheel[T]) unlink(nodeIdx int32) bool {
	n := tw.arena.getNode(nodeIdx)

	if n.expiration < tw.currentTime+tw.interval {
		idx := (n.expiration / tw.tick) % tw.size
		return tw.buckets[idx].remove(tw.arena, nodeIdx)
	}

	if tw.overflow != nil {
		return tw.overflow.unlink(nodeIdx)
	}

	return false
}

func (tw *TimingWheel[T]) advanceClock(targetTimeNs int64, root *TimingWheel[T]) (dueValues []T) {
	for targetTimeNs >= tw.currentTime+tw.tick {
		tw.currentTime += tw.tick

		idx := (tw.currentTime / tw.tick) % tw.size
		head := tw.buckets[idx].flush()

		curr := head
		for curr != NullIndex {
			n := tw.arena.getNode(curr)
			next := n.next

			if n.expiration < root.currentTime+root.tick {
				dueValues = append(dueValues, n.value)

				tw.arena.free(curr)
			} else {
				root.reinsert(curr)
			}

			curr = next
		}
	}

	if tw.overflow != nil {
		dueValues = append(dueValues, tw.overflow.advanceClock(targetTimeNs, root)...)
	}

	return
}
