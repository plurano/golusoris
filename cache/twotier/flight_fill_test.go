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
	"time"

	"github.com/stretchr/testify/require"
)

// flightFillSignalTimeout bounds setup and teardown waits so a broken gate fails fast instead of hanging.
const flightFillSignalTimeout = 5 * time.Second

// flightFillRedWindow bounds how long the red proof waits for Get B before opening Get A's decode gate.
const flightFillRedWindow = 2 * time.Second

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

// startAsyncGet launches view.Get in a background goroutine and reports its outcome on a buffered channel.
func startAsyncGet[V any](ctx context.Context, view *Typed[V], key string, loader Loader[V]) <-chan asyncGetResult[V] {
	done := make(chan asyncGetResult[V], 1)
	go func() {
		value, err := view.Get(ctx, key, loader)
		done <- asyncGetResult[V]{value: value, err: err}
	}()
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

// waitLoaderOrReturn waits up to flightFillRedWindow for Get B to invoke its loader or return early before opening Get A's gate.
func waitLoaderOrReturn[V any](loaderCalled <-chan struct{}, done <-chan asyncGetResult[V]) (asyncGetResult[V], bool) {
	select {
	case <-loaderCalled:
		var zero asyncGetResult[V]
		return zero, false
	case out := <-done:
		return out, true
	case <-time.After(flightFillRedWindow):
		var zero asyncGetResult[V]
		return zero, false
	}
}

// TestFlightFill_NoSecondLoadAfterFlightEnds proves L1 is filled inside the flight before waiters are released:
// Get B joins during the flight (or hits L1 if scheduled after release; the 2s window only bounds the red proof),
// and Get C starting after the flight ends is served from L1 instead of missing into L2 or the loader.
func TestFlightFill_NoSecondLoadAfterFlightEnds(t *testing.T) {
	t.Parallel()
	for mode, build := range typedViewModes() {
		t.Run(mode, func(subtest *testing.T) {
			subtest.Parallel()
			runFlightFillNoSecondLoad(subtest, build(subtest))
		})
	}
}

// runFlightFillNoSecondLoad parks Get A in its first JSON decode so Get B joins during the flight, then checks Get C after the flight is served from L1.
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
	bLoaderCalled := make(chan struct{}, 1)
	doneB := startAsyncGet(ctx, view, "k", func(context.Context) (gatedDecodeValue, error) {
		if bLoads.Add(1) == 1 {
			bLoaderCalled <- struct{}{}
		}
		return gatedDecodeValue{}, errUnexpectedLoad
	})

	outB, bReturned := waitLoaderOrReturn(bLoaderCalled, doneB)
	openGate()

	outA := awaitAsyncGet(t, doneA, "Get A")
	if !bReturned {
		outB = awaitAsyncGet(t, doneB, "Get B")
	}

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
		t.Run(mode, func(subtest *testing.T) {
			subtest.Parallel()
			runFlightFillUndecodableInstallsNothing(subtest, build(subtest))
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
		t.Run(mode, func(subtest *testing.T) {
			subtest.Parallel()
			runFlightFillWriteDuringFlightWins(subtest, build(subtest))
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
