// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package twotier

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

// flightFillSignalTimeout bounds setup and teardown waits so a broken gate fails fast instead of hanging.
const flightFillSignalTimeout = 5 * time.Second

var (
	decodeGateSeq        atomic.Int64
	decodeGates          sync.Map
	errAlwaysUndecodable = errors.New("cache/twotier: undecodable test value")
	errUnexpectedLoad    = errors.New("cache/twotier: unexpected second loader call")
)

// firstDecodeGate pauses the first UnmarshalJSON call for one test key while letting later decodes finish immediately.
type firstDecodeGate struct {
	calls   atomic.Int32
	entered chan struct{}
	open    chan struct{}
}

// newFirstDecodeGate registers an isolated gate in decodeGates so parallel subtests can block a zero-initialized decode target.
func newFirstDecodeGate(t *testing.T) (int64, *firstDecodeGate, func()) {
	t.Helper()
	id := decodeGateSeq.Add(1)
	gate := &firstDecodeGate{
		entered: make(chan struct{}),
		open:    make(chan struct{}),
	}
	decodeGates.Store(id, gate)
	openOnce := sync.OnceFunc(func() { close(gate.open) })
	t.Cleanup(func() {
		openOnce()
		decodeGates.Delete(id)
	})
	return id, gate, openOnce
}

// gatedDecodeValue round-trips its gate ID in JSON so UnmarshalJSON on a fresh zero value can locate the subtest's gate.
type gatedDecodeValue struct {
	GateID int64 `json:"gate_id"`
	Value  int   `json:"value"`
}

// UnmarshalJSON blocks on the subtest's gate channel the first time it runs and decodes immediately on subsequent calls.
func (v *gatedDecodeValue) UnmarshalJSON(data []byte) error {
	type plain gatedDecodeValue
	var decoded plain
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	*v = gatedDecodeValue(decoded)
	if rawGate, ok := decodeGates.Load(decoded.GateID); ok {
		if gate, isGate := rawGate.(*firstDecodeGate); isGate && gate.calls.Add(1) == 1 {
			close(gate.entered)
			<-gate.open
		}
	}
	return nil
}

// undecodableValue marshals cleanly as JSON while failing every UnmarshalJSON call.
type undecodableValue struct {
	Value int `json:"value"`
}

// UnmarshalJSON returns errAlwaysUndecodable so neither the in-flight fill nor the caller can decode the payload.
func (*undecodableValue) UnmarshalJSON([]byte) error {
	return errAlwaysUndecodable
}

// asyncGetResult captures the return pair of a background Typed.Get call.
type asyncGetResult[V any] struct {
	value V
	err   error
}

// startAsyncGet waits for the goroutine to reach Get so synctest.Wait cannot mistake a startup delay for a blocked Get.
func startAsyncGet[V any](ctx context.Context, view *Typed[V], key string, loader Loader[V]) <-chan asyncGetResult[V] {
	started := make(chan struct{})
	done := make(chan asyncGetResult[V], 1)
	go func() {
		close(started)
		value, err := view.Get(ctx, key, loader)
		done <- asyncGetResult[V]{value: value, err: err}
	}()
	<-started
	return done
}

// awaitFlightFillSignal waits for ch to close or fails the test after flightFillSignalTimeout.
func awaitFlightFillSignal(t *testing.T, ch <-chan struct{}, message string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(flightFillSignalTimeout):
		t.Fatal(message)
	}
}

// awaitAsyncGet waits for a background Get to finish within flightFillSignalTimeout.
func awaitAsyncGet[V any](t *testing.T, done <-chan asyncGetResult[V], label string) asyncGetResult[V] {
	t.Helper()
	select {
	case out := <-done:
		return out
	case <-time.After(flightFillSignalTimeout):
		t.Fatalf("cache/twotier: %s did not return within %s", label, flightFillSignalTimeout)
		var zero asyncGetResult[V]
		return zero
	}
}

// TestFlightFill_NoSecondLoadAfterFlightEnds verifies that the flight fills L1 before releasing waiters.
func TestFlightFill_NoSecondLoadAfterFlightEnds(t *testing.T) {
	t.Parallel()
	testFlightModes(t, runFlightFillNoSecondLoad)
}

// testFlightModes keeps all cache workers inside the bubble so a blocked waiter is observable.
func testFlightModes(t *testing.T, run func(*testing.T, *TwoTier)) {
	t.Helper()
	for mode, build := range typedViewModes() {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				tt := build(t)
				// The expiry worker of L1 outlives the test, and synctest refuses to end a bubble with a live goroutine.
				t.Cleanup(func() { require.True(t, tt.l1.StopAllGoroutines()) })
				run(t, tt)
			})
		})
	}
}

// runFlightFillNoSecondLoad checks that Get B shares Get A's flight and Get C hits L1 after the flight ends.
func runFlightFillNoSecondLoad(t *testing.T, tt *TwoTier) {
	t.Helper()
	ctx := t.Context()
	gateID, gate, openGate := newFirstDecodeGate(t)
	want := gatedDecodeValue{GateID: gateID, Value: 77}
	view := NewTyped[gatedDecodeValue](tt, "n")

	doneA := startAsyncGet(ctx, view, "k", func(context.Context) (gatedDecodeValue, error) {
		return want, nil
	})
	awaitFlightFillSignal(t, gate.entered, "cache/twotier: Get A never entered first decode")

	var bLoads atomic.Int32
	doneB := startAsyncGet(ctx, view, "k", func(context.Context) (gatedDecodeValue, error) {
		bLoads.Add(1)
		return gatedDecodeValue{}, errUnexpectedLoad
	})

	// Keep Get A in its first decode until Get B is blocked on the flight or has returned.
	synctest.Wait()
	openGate()

	outA := awaitAsyncGet(t, doneA, "Get A")
	outB := awaitAsyncGet(t, doneB, "Get B")

	require.Zero(t, bLoads.Load(), "Get B must not run its loader")
	require.NoError(t, outA.err)
	require.NoError(t, outB.err)
	require.Equal(t, want, outA.value)
	require.Equal(t, want, outB.value)
	if stub, ok := tt.l2.(*stubL2); ok {
		require.EqualValues(t, 1, stub.getCalls.Load(), "Get B must not miss L1 and start a second L2 lookup")
	}
	require.GreaterOrEqual(t, gate.calls.Load(), int32(2))

	requirePostFlightL1Hit(t, tt, view, want)
}

// requirePostFlightL1Hit guards against skipping the in-flight L1 install, which would make Get C after the flight re-query L2 or re-run the loader.
func requirePostFlightL1Hit(t *testing.T, tt *TwoTier, view *Typed[gatedDecodeValue], want gatedDecodeValue) {
	t.Helper()
	var cLoads atomic.Int32
	got, err := view.Get(t.Context(), "k", func(context.Context) (gatedDecodeValue, error) {
		cLoads.Add(1)
		return gatedDecodeValue{}, errUnexpectedLoad
	})
	require.Zero(t, cLoads.Load(), "Get C must not run its loader after the flight ends")
	require.NoError(t, err)
	require.Equal(t, want, got)
	if stub, ok := tt.l2.(*stubL2); ok {
		require.EqualValues(t, 1, stub.getCalls.Load(), "Get C must not miss L1 and start a second L2 lookup")
	}
}

// TestFlightFill_UndecodableResultInstallsNothing verifies that a decode failure inside the flight leaves L1 empty.
func TestFlightFill_UndecodableResultInstallsNothing(t *testing.T) {
	t.Parallel()
	for mode, build := range typedViewModes() {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			runFlightFillUndecodableInstallsNothing(t, build(t))
		})
	}
}

// runFlightFillUndecodableInstallsNothing checks that Get wraps the decode error and a follow-up Get still calls its loader once.
func runFlightFillUndecodableInstallsNothing(t *testing.T, tt *TwoTier) {
	t.Helper()
	ctx := t.Context()
	view := NewTyped[undecodableValue](tt, "n")

	_, err := view.Get(ctx, "k", func(context.Context) (undecodableValue, error) {
		return undecodableValue{Value: 1}, nil
	})
	require.ErrorIs(t, err, errAlwaysUndecodable)

	var loads atomic.Int32
	_, secondErr := view.Get(ctx, "k", func(context.Context) (undecodableValue, error) {
		loads.Add(1)
		return undecodableValue{Value: 2}, nil
	})
	require.ErrorIs(t, secondErr, errAlwaysUndecodable)
	require.EqualValues(t, 1, loads.Load())
}

// TestFlightFill_WriteDuringFlightWins verifies that a Set committed during an in-flight load supersedes the in-flight L1 fill.
func TestFlightFill_WriteDuringFlightWins(t *testing.T) {
	t.Parallel()
	for mode, build := range typedViewModes() {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			runFlightFillWriteDuringFlightWins(t, build(t))
		})
	}
}

// runFlightFillWriteDuringFlightWins blocks Get A in its loader while Set writes a newer value and confirms Set wins afterward.
func runFlightFillWriteDuringFlightWins(t *testing.T, tt *TwoTier) {
	t.Helper()
	ctx := t.Context()
	view := NewTyped[int](tt, "n")

	started := make(chan struct{})
	release := make(chan struct{})
	releaseOnce := sync.OnceFunc(func() { close(release) })
	t.Cleanup(releaseOnce)

	doneA := startAsyncGet(ctx, view, "k", func(context.Context) (int, error) {
		close(started)
		<-release
		return 1, nil
	})
	awaitFlightFillSignal(t, started, "cache/twotier: Get A never entered loader")

	require.NoError(t, view.Set(ctx, "k", 2))
	releaseOnce()

	outA := awaitAsyncGet(t, doneA, "Get A")
	require.NoError(t, outA.err)
	require.Equal(t, 1, outA.value)

	got, err := view.Get(ctx, "k", func(context.Context) (int, error) {
		return 0, errUnexpectedLoad
	})
	require.NoError(t, err)
	require.Equal(t, 2, got)
}

// TestFlightFill_DeleteDuringLoad catches Gets that join a pre-Delete load or let it overwrite the new L1 value.
func TestFlightFill_DeleteDuringLoad(t *testing.T) {
	t.Parallel()
	testFlightModes(t, func(t *testing.T, tt *TwoTier) {
		t.Helper()
		ctx := t.Context()
		view := NewTyped[int](tt, "n")
		entered, release := make(chan struct{}), make(chan struct{})
		unblock := sync.OnceFunc(func() { close(release) })
		defer unblock()
		doneA := startAsyncGet(ctx, view, "a", func(context.Context) (int, error) {
			close(entered)
			<-release
			return 1, nil
		})
		awaitFlightFillSignal(t, entered, "Get A never entered its loader")
		require.NoError(t, view.Delete(ctx, "a"))

		var bLoads atomic.Int32
		doneB := startAsyncGet(ctx, view, "a", countingLoader(&bLoads, 2))
		synctest.Wait()
		if len(doneB) == 0 {
			// Bypass getAfterMiss to identify which flight blocked Get B.
			fallback := startLateFallback(ctx, view, view.l1Snapshot("n:a").epoch, func(context.Context) (int, error) {
				return 0, errUnexpectedLoad
			})
			synctest.Wait()
			require.Len(t, fallback, 1, "Get B joined Get A's pre-Delete loadFlight")
			t.Fatal("Get B joined Get A's pre-Delete getAfterMiss flight")
		}
		outB := awaitAsyncGet(t, doneB, "Get B")
		require.NoError(t, outB.err)
		require.Equal(t, 2, outB.value)
		require.EqualValues(t, 1, bLoads.Load(), "Get B must run its own loader once")

		unblock()
		outA := awaitAsyncGet(t, doneA, "Get A")
		require.NoError(t, outA.err)
		require.Equal(t, 1, outA.value)

		var cLoads atomic.Int32
		got, err := view.Get(ctx, "a", countingLoader(&cLoads, 3))
		require.NoError(t, err)
		require.Zero(t, cLoads.Load(), "Get C must not run its loader")
		require.Equal(t, 2, got, "Get A overwrote Get B's post-Delete L1 value")
		if stub, ok := tt.l2.(*stubL2); ok {
			require.EqualValues(t, 2, stub.getCalls.Load(), "Get C must hit L1 without reading L2")
		}
	})
}

// TestFlightFill_L2Decodes guards against decoding a validated L2 hit again for L1.
func TestFlightFill_L2Decodes(t *testing.T) {
	t.Parallel()
	id, gate, open := newFirstDecodeGate(t)
	open()
	want := gatedDecodeValue{GateID: id, Value: 42}
	stub := newStubL2()
	raw, err := json.Marshal(want)
	require.NoError(t, err)
	stub.data["n:k"] = raw
	view := NewTyped[gatedDecodeValue](newTestTwoTier(t, stub), "n")

	got, getErr := view.Get(t.Context(), "k", func(context.Context) (gatedDecodeValue, error) {
		return gatedDecodeValue{}, errUnexpectedLoad
	})
	require.NoError(t, getErr)
	require.Equal(t, want, got)
	requirePostFlightL1Hit(t, view.tt, view, want)
	require.EqualValues(t, 2, gate.calls.Load(), "one decode for L1 and one for the caller")
}

// warmBeforeLateGet lets another flight finish between the late Get's snapshot and admission.
func warmBeforeLateGet[First, Late ~int](t *testing.T, stub *stubL2) (*Typed[Late], uint64) {
	t.Helper()
	stub.data["n:a"] = []byte("1")
	tt := newTestTwoTier(t, stub)
	late := NewTyped[Late](tt, "n")
	miss := late.l1Snapshot("n:a")
	require.False(t, miss.ok)
	require.False(t, miss.fenced)
	first := NewTyped[First](tt, "n")
	require.NoError(t, readCachedL2LockTestKey(t.Context(), first, "a", 1))
	require.True(t, first.l1Snapshot("n:a").ok)
	require.EqualValues(t, 1, stub.getCalls.Load())
	return late, miss.epoch
}

// TestFlightFill_LateGet guards against repeating the completed flight's L2 read.
func TestFlightFill_LateGet(t *testing.T) {
	t.Parallel()
	stub := newStubL2()
	view, epoch := warmBeforeLateGet[int, int](t, stub)
	require.NoError(t, stub.Del(t.Context(), "n:a"))
	var loads atomic.Int32
	got, err := view.getAfterMiss(t.Context(), "n:a", epoch, countingLoader(&loads, 3))
	require.NoError(t, err)
	require.EqualValues(t, 1, stub.getCalls.Load())
	require.Zero(t, loads.Load())
	require.Equal(t, 1, got)
}

// TestFlightFill_LateGetEpoch keeps an older miss from using a warm entry across epochs.
func TestFlightFill_LateGetEpoch(t *testing.T) {
	t.Parallel()
	armL2LockWatchdog(t)
	stub := newStubL2()
	view, epoch := warmBeforeLateGet[int, int](t, stub)
	moveFencedFillEpoch(t, nil, view, epoch)
	require.NoError(t, stub.Del(t.Context(), "n:a"))
	var loads atomic.Int32
	got, err := view.getAfterMiss(t.Context(), "n:a", epoch, countingLoader(&loads, 2))
	require.NoError(t, err)
	require.EqualValues(t, 2, stub.getCalls.Load())
	require.EqualValues(t, 1, loads.Load())
	require.Equal(t, 2, got)
	require.Equal(t, 1, view.l1Snapshot("n:a").cached)
}

// TestFlightFill_LateGetFenced keeps the warm entry from hiding a pending Set's L2 value.
func TestFlightFill_LateGetFenced(t *testing.T) {
	t.Parallel()
	armL2LockWatchdog(t)
	ctx := t.Context()
	stub := newStubL2()
	view, epoch := warmBeforeLateGet[int, int](t, stub)
	entered, release, hook := blockL2Write(t, "set", "2")
	stub.afterWrite = hook
	write := startL2LockOperation(t, release, func() error { return view.Set(ctx, "a", 2) })
	waitL2LockSignal(t, entered, "Set did not publish to L2")
	var loads atomic.Int32
	got, err := view.getAfterMiss(ctx, "n:a", epoch, countingLoader(&loads, 3))
	require.NoError(t, err)
	require.EqualValues(t, 2, stub.getCalls.Load())
	require.Zero(t, loads.Load())
	require.Equal(t, 2, got)
	require.False(t, view.l1Snapshot("n:a").ok)
	release()
	write.requireDone(t, "Set did not finish")
}

// TestFlightFill_LateGetOtherType requires a new flight even when the two types encode identically.
func TestFlightFill_LateGetOtherType(t *testing.T) {
	t.Parallel()
	type other int
	stub := newStubL2()
	view, epoch := warmBeforeLateGet[other, int](t, stub)
	stub.data["n:a"] = []byte("2")
	var loads atomic.Int32
	got, err := view.getAfterMiss(t.Context(), "n:a", epoch, countingLoader(&loads, 3))
	require.NoError(t, err)
	require.EqualValues(t, 2, stub.getCalls.Load())
	require.Zero(t, loads.Load())
	require.Equal(t, 2, got)
	require.Equal(t, 2, view.l1Snapshot("n:a").cached)
}

type decodeOnlyInt int

// MarshalJSON fails so a test can tell a handed-over L1 entry from a re-encoded one.
func (decodeOnlyInt) MarshalJSON() ([]byte, error) {
	return nil, errStub
}

// TestFlightFill_LateGetNoEncode guards against re-encoding a warm entry for its own type.
func TestFlightFill_LateGetNoEncode(t *testing.T) {
	t.Parallel()
	stub := newStubL2()
	view, epoch := warmBeforeLateGet[decodeOnlyInt, decodeOnlyInt](t, stub)
	stub.data["n:a"] = []byte("2")
	got, err := view.getAfterMiss(t.Context(), "n:a", epoch, func(context.Context) (decodeOnlyInt, error) {
		return 0, errUnexpectedLoad
	})
	require.NoError(t, err)
	require.EqualValues(t, 1, got)
	require.EqualValues(t, 1, stub.getCalls.Load())
}

type narrowView struct {
	A int `json:"a"`
}

type wideView struct {
	A int `json:"a"`
	B int `json:"b"`
}

// TestFlightFill_WarmFlightKeepsOtherTypesFields guards a wider view that joins a flight ended by a narrower L1 entry.
func TestFlightFill_WarmFlightKeepsOtherTypesFields(t *testing.T) {
	t.Parallel()
	armL2LockWatchdog(t)
	ctx := t.Context()
	stub := newStubL2()
	stub.data["n:a"] = []byte(`{"a":1,"b":2}`)
	tt := newTestTwoTier(t, stub)
	narrow, wide := NewTyped[narrowView](tt, "n"), NewTyped[wideView](tt, "n")
	_, err := narrow.Get(ctx, "a", func(context.Context) (narrowView, error) { return narrowView{}, errUnexpectedLoad })
	require.NoError(t, err)
	warm := narrow.l1Snapshot("n:a")
	require.True(t, warm.ok)

	entered, blocked := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(blocked) })
	leader := startL2LockOperation(t, release, func() error {
		_, _, flightErr := tt.group.Do(ctx, flightKey{key: "n:a", epoch: warm.epoch}, func(context.Context) (flightResult, error) {
			close(entered)
			<-blocked
			return flightResult{warm: warmValue[narrowView]{warm.cached}}, nil
		})
		return flightErr
	})
	waitL2LockSignal(t, entered, "the warm flight did not start")
	var got wideView
	waiter := startL2LockOperation(t, release, func() error {
		var getErr error
		got, getErr = wide.Get(ctx, "a", func(context.Context) (wideView, error) { return wideView{}, errUnexpectedLoad })
		return getErr
	})
	waiter.requireBlocked(t, "sync.WaitGroup.Wait", "golang.org/x/sync/singleflight.(*Group).Do(")
	release()
	leader.requireDone(t, "the warm flight did not end")
	waiter.requireDone(t, "the wider view did not return")
	require.Equal(t, wideView{A: 1, B: 2}, got)
	require.EqualValues(t, 2, stub.getCalls.Load(), "the wider view reads the stored bytes once")
}

// startAfterWarmMiss pauses a narrow leader until the caller that missed before the fill has joined it.
func startAfterWarmMiss[V any](t *testing.T, view *Typed[V], loader Loader[V]) <-chan asyncGetResult[V] {
	t.Helper()
	ctx := t.Context()
	miss := view.l1Snapshot("n:a")
	require.False(t, miss.ok)
	narrow := NewTyped[narrowView](view.tt, "n")
	narrow.setL1("n:a", narrowView{A: 1})
	warm := narrow.l1Snapshot("n:a")
	require.True(t, warm.ok)
	require.Equal(t, miss.epoch, warm.epoch)
	done := make(chan asyncGetResult[V], 1)
	_, shared, err := view.tt.group.Do(ctx, flightKey{key: "n:a", epoch: warm.epoch}, func(context.Context) (flightResult, error) {
		go func() {
			value, getErr := view.getAfterMiss(ctx, "n:a", miss.epoch, loader)
			done <- asyncGetResult[V]{value: value, err: getErr}
		}()
		synctest.Wait()
		return flightResult{warm: warmValue[narrowView]{warm.cached}}, nil
	})
	require.NoError(t, err)
	require.True(t, shared)
	return done
}

// TestFlightFill_WarmInterface guards against treating assignability to any as identical view types.
func TestFlightFill_WarmInterface(t *testing.T) {
	t.Parallel()
	testFlightModes(t, func(t *testing.T, tt *TwoTier) {
		t.Helper()
		stub, shared := tt.l2.(*stubL2)
		if shared {
			stub.data["n:a"] = []byte(`{"a":1,"b":2}`)
		}
		var loads atomic.Int32
		done := startAfterWarmMiss(t, NewTyped[any](tt, "n"), func(context.Context) (any, error) {
			loads.Add(1)
			return wideView{A: 1, B: 2}, nil
		})
		out := awaitAsyncGet(t, done, "interface waiter")
		require.NoError(t, out.err)
		require.Equal(t, map[string]any{"a": float64(1), "b": float64(2)}, out.value)
		if shared {
			require.EqualValues(t, 1, stub.getCalls.Load())
			require.Zero(t, loads.Load())
		} else {
			require.EqualValues(t, 1, loads.Load())
		}
	})
}

// TestFlightFill_FallbackFirst catches ordinary misses that start another loader during fallback.
func TestFlightFill_FallbackFirst(t *testing.T) {
	t.Parallel()
	testFlightModes(t, func(t *testing.T, tt *TwoTier) {
		t.Helper()
		runOverlappingLoads(t, tt, true)
	})
}

// TestFlightFill_OrdinaryFirst catches a late fallback that bypasses an ordinary load.
func TestFlightFill_OrdinaryFirst(t *testing.T) {
	t.Parallel()
	testFlightModes(t, func(t *testing.T, tt *TwoTier) {
		t.Helper()
		runOverlappingLoads(t, tt, false)
	})
}

// startLateFallback resumes a waiter just after it rejected the previous flight's warm result.
func startLateFallback(ctx context.Context, view *Typed[int], epoch uint64, loader Loader[int]) <-chan asyncGetResult[int] {
	done := make(chan asyncGetResult[int], 1)
	go func() {
		result, err := view.loadFlight(ctx, "n:a", epoch, loader)
		var value int
		if err == nil {
			value, err = decodeLoadedValue[int](result.raw)
		}
		done <- asyncGetResult[int]{value: value, err: err}
	}()
	return done
}

// runOverlappingLoads holds the first load until the second caller has joined or started a duplicate.
func runOverlappingLoads(t *testing.T, tt *TwoTier, fallbackFirst bool) {
	t.Helper()
	view := NewTyped[int](tt, "n")
	epoch := view.l1Snapshot("n:a").epoch
	entered, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	t.Cleanup(unblock)
	var loads atomic.Int32
	loader := func(ctx context.Context) (int, error) {
		if loads.Add(1) == 1 {
			close(entered)
		}
		<-release
		return 42, ctx.Err()
	}
	var first, second <-chan asyncGetResult[int]
	if fallbackFirst {
		first = startAfterWarmMiss(t, view, loader)
	} else {
		NewTyped[narrowView](tt, "n").setL1("n:a", narrowView{A: 1})
		first = startAsyncGet(t.Context(), view, "a", loader)
	}
	awaitFlightFillSignal(t, entered, "first loader did not start")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if fallbackFirst {
		second = startAsyncGet(ctx, view, "a", loader)
	} else {
		second = startLateFallback(ctx, view, epoch, loader)
	}
	synctest.Wait()
	cancel()
	unblock()
	a, b := awaitAsyncGet(t, first, "first caller"), awaitAsyncGet(t, second, "second caller")
	require.EqualValues(t, 1, loads.Load())
	require.NoError(t, a.err)
	require.NoError(t, b.err)
	require.Equal(t, 42, a.value)
	require.Equal(t, 42, b.value)
	if stub, ok := tt.l2.(*stubL2); ok {
		require.EqualValues(t, 1, stub.getCalls.Load())
	}
}

// TestFlightFill_ReloadCarriesBytes keeps a reload flight usable for every type even when L1 is warm for its leader.
func TestFlightFill_ReloadCarriesBytes(t *testing.T) {
	t.Parallel()
	stub := newStubL2()
	view, epoch := warmBeforeLateGet[int, int](t, stub)
	result, err := view.loadFlight(t.Context(), "n:a", epoch, func(context.Context) (int, error) {
		return 0, errUnexpectedLoad
	})
	require.NoError(t, err)
	require.Equal(t, []byte("1"), result.raw)
	require.Nil(t, result.warm)
}

// TestFlightFill_IndependentCopies protects L1 from both the loader's owner and the flight caller.
func TestFlightFill_IndependentCopies(t *testing.T) {
	t.Parallel()
	for _, source := range []string{"L2", "loader"} {
		t.Run(source, func(t *testing.T) {
			t.Parallel()
			stub := newStubL2()
			if source == "L2" {
				stub.data["n:k"] = []byte("[1]")
			}
			view := NewTyped[[]int](newTestTwoTier(t, stub), "n")
			original := []int{1}
			loads := 0
			loader := func(context.Context) ([]int, error) {
				loads++
				return original, nil
			}
			got, err := view.Get(t.Context(), "k", loader)
			require.NoError(t, err)
			require.Equal(t, []int{1}, got)
			got[0] = 2
			require.Equal(t, []int{1}, original)
			original[0] = 3
			next, nextErr := view.Get(t.Context(), "k", loader)
			require.NoError(t, nextErr)
			require.Equal(t, []int{1}, next)
			require.EqualValues(t, 1, stub.getCalls.Load())
			if source == "L2" {
				require.Zero(t, loads)
			} else {
				require.Equal(t, 1, loads)
			}
		})
	}
}
