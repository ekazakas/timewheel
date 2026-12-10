package timewheel

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTimingWheel_AddAndExpire(t *testing.T) {
	start := time.Unix(1000, 0)

	tw := NewTimingWheel[string](100*time.Millisecond, int64(10), start)

	require.NotEqual(t, NullIndex, tw.Add(start.Add(200*time.Millisecond).UnixNano(), "task-200ms"))
	require.NotEqual(t, NullIndex, tw.Add(start.Add(500*time.Millisecond).UnixNano(), "task-500ms"))

	assert.Equal(t, []string{"task-200ms"}, tw.AdvanceClock(start.Add(300*time.Millisecond)))
	assert.Equal(t, []string{"task-500ms"}, tw.AdvanceClock(start.Add(600*time.Millisecond)))
}

func TestTimingWheel_PastExpiration(t *testing.T) {
	start := time.Unix(1000, 0)

	tw := NewTimingWheel[string](time.Second, 10, start)

	assert.Equal(t, NullIndex, tw.Add(start.Add(-1*time.Second).UnixNano(), "past-task"))
}

func TestTimingWheel_Remove(t *testing.T) {
	start := time.Unix(1000, 0)

	tw := NewTimingWheel[string](time.Second, 10, start)

	nodeIdx := tw.Add(start.Add(3*time.Second).UnixNano(), "cancel-me")
	require.NotEqual(t, NullIndex, nodeIdx)

	assert.True(t, tw.Remove(nodeIdx))
	assert.False(t, tw.Remove(nodeIdx))

	assert.Empty(t, tw.AdvanceClock(start.Add(5*time.Second)))
}

func TestTimingWheel_OverflowWheelCascade(t *testing.T) {
	start := time.Unix(1000, 0)

	tw := NewTimingWheel[string](time.Second, int64(10), start)

	nodeIdx := tw.Add(start.Add(15*time.Second).UnixNano(), "overflow-task")
	require.NotEqual(t, NullIndex, nodeIdx)
	require.NotNil(t, tw.overflow)

	assert.Contains(t, tw.AdvanceClock(start.Add(16*time.Second)), "overflow-task")
}

func TestTimingWheel_CascadeAndRemove(t *testing.T) {
	start := time.Unix(1000, 0)

	tw := NewTimingWheel[string](time.Second, int64(10), start)

	cancelIdx := tw.Add(start.Add(17*time.Second).UnixNano(), "cancel-after-cascade")

	require.NotEqual(t, NullIndex, tw.Add(start.Add(15*time.Second).UnixNano(), "keep-after-cascade"))
	require.NotEqual(t, NullIndex, cancelIdx)

	assert.Empty(t, tw.AdvanceClock(start.Add(12*time.Second)))

	assert.True(t, tw.Remove(cancelIdx))
	assert.False(t, tw.Remove(cancelIdx))

	assert.Equal(t, []string{"keep-after-cascade"}, tw.AdvanceClock(start.Add(15*time.Second)))
	assert.Empty(t, tw.AdvanceClock(start.Add(18*time.Second)))
}

func TestTimingWheel_MultiLevelAndOverflowRemove(t *testing.T) {
	start := time.Unix(1000, 0)

	tw := NewTimingWheel[string](time.Second, 4, start)

	cancelInOverflow := tw.Add(start.Add(10*time.Second).UnixNano(), "cancel-in-overflow")

	require.NotEqual(t, NullIndex, cancelInOverflow)
	require.NotEqual(t, NullIndex, tw.Add(start.Add(25*time.Second).UnixNano(), "deep-task"))
	require.NotNil(t, tw.overflow)
	require.NotNil(t, tw.overflow.overflow)

	assert.True(t, tw.Remove(cancelInOverflow))
	assert.False(t, tw.Remove(cancelInOverflow))

	assert.Empty(t, tw.AdvanceClock(start.Add(16*time.Second)))
	assert.Empty(t, tw.AdvanceClock(start.Add(24*time.Second)))

	assert.Equal(t, []string{"deep-task"}, tw.AdvanceClock(start.Add(25*time.Second)))
}

func TestTimingWheel_SameBucketRemovalAndBoundaries(t *testing.T) {
	start := time.Unix(1000, 0)

	tw := NewTimingWheel[string](100*time.Millisecond, 10, start)

	assert.Equal(t, NullIndex, tw.Add(start.Add(99*time.Millisecond).UnixNano(), "sub-tick"))
	require.NotEqual(t, NullIndex, tw.Add(start.Add(100*time.Millisecond).UnixNano(), "exact-tick"))

	headIdx := tw.Add(start.Add(310*time.Millisecond).UnixNano(), "head")
	midIdx := tw.Add(start.Add(330*time.Millisecond).UnixNano(), "middle")
	require.NotEqual(t, NullIndex, tw.Add(start.Add(350*time.Millisecond).UnixNano(), "keep"))
	tailIdx := tw.Add(start.Add(390*time.Millisecond).UnixNano(), "tail")

	assert.True(t, tw.Remove(midIdx))
	assert.True(t, tw.Remove(headIdx))
	assert.True(t, tw.Remove(tailIdx))
	assert.False(t, tw.Remove(NullIndex))

	assert.Equal(t, []string{"exact-tick"}, tw.AdvanceClock(start.Add(100*time.Millisecond)))
	assert.Equal(t, []string{"keep"}, tw.AdvanceClock(start.Add(300*time.Millisecond)))
}

func TestTimingWheel_BackwardClockAndLazyOverflow(t *testing.T) {
	start := time.Unix(1000, 0)

	tw := NewTimingWheel[string](time.Second, 10, start)

	assert.Empty(t, tw.AdvanceClock(start.Add(7*time.Second)))
	assert.Nil(t, tw.overflow)

	assert.Empty(t, tw.AdvanceClock(start.Add(4*time.Second)))
	assert.Empty(t, tw.AdvanceClock(start.Add(7*time.Second)))

	require.NotEqual(t, NullIndex, tw.Add(start.Add(14*time.Second).UnixNano(), "lazy-overflow"))

	assert.Empty(t, tw.AdvanceClock(start.Add(13*time.Second)))
	assert.Equal(t, []string{"lazy-overflow"}, tw.AdvanceClock(start.Add(14*time.Second)))
}

func TestTimingWheel_ShrinkAndReuse(t *testing.T) {
	start := time.Unix(1000, 0)

	tw := NewTimingWheel[int](100*time.Millisecond, 10, start)

	for i := range 50 {
		tw.Add(start.Add(200*time.Millisecond).UnixNano(), i)
	}

	require.Len(t, tw.AdvanceClock(start.Add(200*time.Millisecond)), 50)

	tw.Shrink()

	require.NotEqual(t, NullIndex, tw.Add(start.Add(500*time.Millisecond).UnixNano(), 999))
	assert.Equal(t, []int{999}, tw.AdvanceClock(start.Add(500*time.Millisecond)))
}

func TestTimingWheel_Replace(t *testing.T) {
	start := time.Unix(1000, 0)

	tw := NewTimingWheel[string](time.Second, 10, start)

	idx := tw.Replace(NullIndex, start.Add(3*time.Second).UnixNano(), "session-1")
	require.NotEqual(t, NullIndex, idx)

	assert.Empty(t, tw.AdvanceClock(start.Add(2*time.Second)))
	newIdx := tw.Replace(idx, start.Add(7*time.Second).UnixNano(), "session-1-updated")
	assert.Equal(t, idx, newIdx)

	assert.Empty(t, tw.AdvanceClock(start.Add(3*time.Second)))
	assert.Empty(t, tw.AdvanceClock(start.Add(6*time.Second)))

	assert.Equal(t, []string{"session-1-updated"}, tw.AdvanceClock(start.Add(7*time.Second)))
}

func TestTimingWheel_ReplaceAcrossOverflowWheels(t *testing.T) {
	start := time.Unix(1000, 0)

	tw := NewTimingWheel[string](time.Second, 10, start)

	idx := tw.Add(start.Add(4*time.Second).UnixNano(), "session-1")
	require.NotEqual(t, NullIndex, idx)
	assert.Nil(t, tw.overflow)

	newIdx := tw.Replace(idx, start.Add(15*time.Second).UnixNano(), "session-1")
	assert.Equal(t, idx, newIdx)
	require.NotNil(t, tw.overflow)

	assert.Empty(t, tw.AdvanceClock(start.Add(4*time.Second)))

	newIdx = tw.Replace(idx, start.Add(8*time.Second).UnixNano(), "session-1")
	assert.Equal(t, idx, newIdx)

	assert.Empty(t, tw.AdvanceClock(start.Add(7*time.Second)))
	assert.Equal(t, []string{"session-1"}, tw.AdvanceClock(start.Add(8*time.Second)))
	assert.Empty(t, tw.AdvanceClock(start.Add(16*time.Second)))
}

func TestTimingWheel_ReplaceAlreadyExpiredFallback(t *testing.T) {
	start := time.Unix(1000, 0)

	tw := NewTimingWheel[string](time.Second, 10, start)

	idx := tw.Add(start.Add(2*time.Second).UnixNano(), "session-1")
	require.NotEqual(t, NullIndex, idx)

	assert.Equal(t, []string{"session-1"}, tw.AdvanceClock(start.Add(2*time.Second)))

	newIdx := tw.Replace(idx, start.Add(6*time.Second).UnixNano(), "session-1-reconnected")
	require.NotEqual(t, NullIndex, newIdx)

	assert.Equal(t, []string{"session-1-reconnected"}, tw.AdvanceClock(start.Add(6*time.Second)))
}

func TestTimingWheel_ReplaceWithPastExpiration(t *testing.T) {
	start := time.Unix(1000, 0)

	tw := NewTimingWheel[string](time.Second, 10, start)

	idx := tw.Add(start.Add(5*time.Second).UnixNano(), "session-1")
	require.NotEqual(t, NullIndex, idx)

	assert.Equal(t, NullIndex, tw.Replace(idx, start.Add(500*time.Millisecond).UnixNano(), "session-1"))
	assert.Empty(t, tw.AdvanceClock(start.Add(6*time.Second)))
}

func TestTimingWheel_ReplaceKeepsSameIndexAndSlot(t *testing.T) {
	start := time.Unix(1000, 0)

	tw := NewTimingWheel[string](time.Second, 10, start)

	initialIdx := tw.Add(start.Add(3*time.Second).UnixNano(), "heartbeat")
	require.NotEqual(t, NullIndex, initialIdx)

	for i := 1; i <= 100; i++ {
		nextExp := start.Add(time.Duration(i+3) * time.Second).UnixNano()
		idx := tw.Replace(initialIdx, nextExp, "heartbeat")
		assert.Equal(t, initialIdx, idx)
	}

	assert.Len(t, tw.arena.chunks, 1)
	assert.Equal(t, int32(1), tw.arena.chunkTop[0])
	assert.Equal(t, int32(1), tw.arena.activeCount[0])
}

func TestTimingWheel_ReplaceZeroAllocs(t *testing.T) {
	start := time.Unix(1000, 0)
	tw := NewTimingWheel[uint64](time.Second, 10, start)

	idx := tw.Add(start.Add(3*time.Second).UnixNano(), 42)
	exp := start.Add(5 * time.Second).UnixNano()

	allocs := testing.AllocsPerRun(1000, func() {
		idx = tw.Replace(idx, exp, 42)
	})

	assert.Zero(t, allocs)
}

func TestTimingWheel_ConcurrentReplaceHeartbeat(t *testing.T) {
	start := time.Unix(1000, 0)

	tw := NewTimingWheel[int](10*time.Millisecond, 100, start)

	const sessions = 20
	const heartbeats = 50

	var wg sync.WaitGroup
	wg.Add(sessions)

	for s := range sessions {
		go func(sessionID int) {
			defer wg.Done()

			idx := tw.Replace(NullIndex, start.Add(100*time.Millisecond).UnixNano(), sessionID)
			require.NotEqual(t, NullIndex, idx)

			for h := 1; h <= heartbeats; h++ {
				exp := start.Add(time.Duration(h+10) * 10 * time.Millisecond).UnixNano()
				nextIdx := tw.Replace(idx, exp, sessionID)
				assert.Equal(t, idx, nextIdx)
				time.Sleep(time.Millisecond)
			}
		}(s)
	}

	wg.Wait()

	assert.Len(t, tw.AdvanceClock(start.Add(2*time.Second)), sessions)
}

func TestTimingWheel_ConcurrentAccess(t *testing.T) {
	start := time.Unix(1000, 0)

	tw := NewTimingWheel[int](10*time.Millisecond, 100, start)

	const goroutines = 10
	const opsPerGoroutine = 500

	var (
		wg           sync.WaitGroup
		keptCount    atomic.Int64
		expiredCount atomic.Int64
	)
	wg.Add(goroutines)

	for g := range goroutines {
		go func(id int) {
			defer wg.Done()
			for i := range opsPerGoroutine {
				idx := tw.Add(start.Add(time.Duration(i+1)*20*time.Millisecond).UnixNano(), id*1000+i)
				if idx == NullIndex {
					continue
				}

				if i%3 == 0 {
					if !tw.Remove(idx) {
						keptCount.Add(1)
					}
				} else {
					keptCount.Add(1)
				}
			}
		}(g)
	}

	stopTicker := make(chan struct{})
	go func() {
		for i := 1; i <= 50; i++ {
			select {
			case <-stopTicker:
				return
			default:
				expiredCount.Add(int64(len(tw.AdvanceClock(start.Add(time.Duration(i*100) * time.Millisecond)))))
				time.Sleep(2 * time.Millisecond)
			}
		}
	}()

	wg.Wait()
	close(stopTicker)

	expiredCount.Add(int64(len(tw.AdvanceClock(start.Add(10 * time.Second)))))

	assert.Equal(t, keptCount.Load(), expiredCount.Load())
}
