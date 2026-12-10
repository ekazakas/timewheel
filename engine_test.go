package timewheel

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEngine_ScheduleAndExpire(t *testing.T) {
	start := time.Unix(1000, 0)
	tick1 := start.Add(300 * time.Millisecond)
	tick2 := start.Add(600 * time.Millisecond)

	tickCh := make(chan time.Time, 10)

	clock := NewMockClock(t)
	clock.EXPECT().TickChan().Return(tickCh).Once()
	clock.EXPECT().Now().Return(start).Twice()
	clock.EXPECT().Now().Return(tick1).Once()
	clock.EXPECT().Now().Return(tick2).Once()
	clock.EXPECT().Stop().Once()

	out := make(chan string, 10)
	wheel := NewTimingWheel[string](100*time.Millisecond, 10, start)
	engine := NewEngine[string](wheel, clock, out)

	engineDone := make(chan error, 1)

	ctx, cancel := context.WithCancel(t.Context())

	go func() {
		engineDone <- engine.Run(ctx)
	}()

	id1 := engine.Schedule(200*time.Millisecond, "job-200ms")
	id2 := engine.Schedule(500*time.Millisecond, "job-500ms")
	require.NotEqual(t, NullIndex, id1)
	require.NotEqual(t, NullIndex, id2)

	tickCh <- tick1

	select {
	case val := <-out:
		assert.Equal(t, "job-200ms", val)
	case <-time.After(1 * time.Second):
		t.Fatal("timed out waiting for job-200ms")
	}

	tickCh <- tick2

	select {
	case val := <-out:
		assert.Equal(t, "job-500ms", val)
	case <-time.After(1 * time.Second):
		t.Fatal("timed out waiting for job-500ms")
	}

	cancel()

	select {
	case err := <-engineDone:
		assert.ErrorIs(t, err, context.Canceled)
	case <-time.After(1 * time.Second):
		t.Fatal("engine failed to stop")
	}
}

func TestEngine_Cancel(t *testing.T) {
	start := time.Unix(1000, 0)
	tick := start.Add(300 * time.Millisecond)

	tickCh := make(chan time.Time, 10)

	clock := NewMockClock(t)
	clock.EXPECT().TickChan().Return(tickCh).Once()
	clock.EXPECT().Now().Return(start).Once()
	clock.EXPECT().Now().Return(tick).Once()
	clock.EXPECT().Stop().Once()

	out := make(chan string, 10)
	wheel := NewTimingWheel[string](100*time.Millisecond, 10, start)
	engine := NewEngine[string](wheel, clock, out)

	engineDone := make(chan error, 1)

	ctx, cancel := context.WithCancel(t.Context())

	go func() {
		engineDone <- engine.Run(ctx)
	}()

	id := engine.Schedule(200*time.Millisecond, "canceled-job")
	require.NotEqual(t, NullIndex, id)

	removed := engine.Remove(id)
	assert.True(t, removed)

	tickCh <- tick

	select {
	case val := <-out:
		t.Fatalf("unexpected value received: %s", val)
	case <-time.After(50 * time.Millisecond):
	}

	cancel()

	select {
	case err := <-engineDone:
		assert.ErrorIs(t, err, context.Canceled)
	case <-time.After(1 * time.Second):
		t.Fatal("engine failed to stop")
	}
}

func TestEngine_ContextCancellationUnblocksFullChannel(t *testing.T) {
	start := time.Unix(1000, 0)
	tick := start.Add(100 * time.Millisecond)

	tickCh := make(chan time.Time, 1)

	clock := NewMockClock(t)
	clock.EXPECT().TickChan().Return(tickCh).Once()
	clock.EXPECT().Now().Return(start).Twice()
	clock.EXPECT().Now().Return(tick).Once()
	clock.EXPECT().Stop().Once()

	out := make(chan string, 1)
	wheel := NewTimingWheel[string](100*time.Millisecond, 10, start)
	engine := NewEngine[string](wheel, clock, out)

	engine.Schedule(100*time.Millisecond, "item-1")
	engine.Schedule(100*time.Millisecond, "item-2")

	engineDone := make(chan error, 1)

	ctx, cancel := context.WithCancel(t.Context())

	go func() {
		engineDone <- engine.Run(ctx)
	}()

	tickCh <- tick

	require.Eventually(t, func() bool {
		return len(out) == 1
	}, time.Second, time.Millisecond)

	cancel()

	select {
	case err := <-engineDone:
		assert.ErrorIs(t, err, context.Canceled)
	case <-time.After(1 * time.Second):
		t.Fatal("engine failed to stop")
	}
}

func TestEngine_ClockChannelClosed(t *testing.T) {
	start := time.Unix(1000, 0)

	tickCh := make(chan time.Time)

	clock := NewMockClock(t)
	clock.EXPECT().TickChan().Return(tickCh).Once()
	clock.EXPECT().Stop().Once()

	out := make(chan string, 10)
	wheel := NewTimingWheel[string](100*time.Millisecond, 10, start)
	engine := NewEngine[string](wheel, clock, out)

	engineDone := make(chan error, 1)

	go func() {
		engineDone <- engine.Run(t.Context())
	}()

	close(tickCh)

	select {
	case err := <-engineDone:
		assert.NoError(t, err)
	case <-time.After(1 * time.Second):
		t.Fatal("engine failed to stop")
	}
}

func TestEngine_Reschedule(t *testing.T) {
	start := time.Unix(1000, 0)
	t150 := start.Add(150 * time.Millisecond)
	t250 := start.Add(250 * time.Millisecond)
	t600 := start.Add(600 * time.Millisecond)

	tickCh := make(chan time.Time, 10)

	clock := NewMockClock(t)
	clock.EXPECT().TickChan().Return(tickCh).Once()
	clock.EXPECT().Now().Return(start).Once()
	clock.EXPECT().Now().Return(t150).Once()
	clock.EXPECT().Now().Return(t250).Once()
	clock.EXPECT().Now().Return(t600).Once()
	clock.EXPECT().Stop().Once()

	out := make(chan string, 10)
	wheel := NewTimingWheel[string](100*time.Millisecond, 10, start)
	engine := NewEngine[string](wheel, clock, out)

	engineDone := make(chan error, 1)

	ctx, cancel := context.WithCancel(t.Context())

	go func() {
		engineDone <- engine.Run(ctx)
	}()

	id := engine.Schedule(200*time.Millisecond, "initial")
	require.NotEqual(t, NullIndex, id)

	newID := engine.Reschedule(id, 400*time.Millisecond, "rescheduled")
	assert.Equal(t, id, newID)

	tickCh <- t250

	select {
	case val := <-out:
		t.Fatalf("fired too early: %s", val)
	case <-time.After(50 * time.Millisecond):
	}

	tickCh <- t600

	select {
	case val := <-out:
		assert.Equal(t, "rescheduled", val)
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for rescheduled job")
	}

	cancel()

	select {
	case err := <-engineDone:
		assert.ErrorIs(t, err, context.Canceled)
	case <-time.After(time.Second):
		t.Fatal("engine failed to stop")
	}
}
