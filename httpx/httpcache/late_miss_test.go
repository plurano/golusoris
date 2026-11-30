// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package httpcache

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	lateMissTarget = "http://provider.test/late-miss"
	lateMissWait   = 5 * time.Second
)

// lateMissPausedKey marks the request the seam blocks after its cache lookup missed.
type lateMissPausedKey struct{}

type lateMissResult struct {
	status string
	body   string
	err    error
}

type lateMissHarness struct {
	transport   http.RoundTripper
	reached     chan struct{}
	release     chan struct{}
	reachedOnce sync.Once
	releaseOnce sync.Once
	origin      atomic.Int32
	seam        atomic.Int32
}

// newLateMissHarness serves respond from the origin; nil serves a fresh "payload".
func newLateMissHarness(t *testing.T, respond func(*http.Request) *http.Response) *lateMissHarness {
	t.Helper()
	if respond == nil {
		respond = func(*http.Request) *http.Response {
			return response(http.StatusOK, "payload", "Cache-Control", "max-age=60")
		}
	}
	h := &lateMissHarness{reached: make(chan struct{}), release: make(chan struct{})}
	c, _ := testCache(t, DefaultOptions())
	c.beforeUpstream = h.pause
	// Registered after testCache, so it runs before Close and never leaves the paused request blocked.
	t.Cleanup(h.releasePaused)
	h.transport = c.Wrap(transportFunc(func(req *http.Request) (*http.Response, error) {
		h.origin.Add(1)
		return respond(req), nil
	}))
	return h
}

func (h *lateMissHarness) pause(req *http.Request) {
	h.seam.Add(1)
	if req.Context().Value(lateMissPausedKey{}) == nil {
		return
	}
	h.reachedOnce.Do(func() { close(h.reached) })
	select {
	case <-h.release:
	case <-req.Context().Done():
	case <-time.After(lateMissWait):
	}
}

func (h *lateMissHarness) releasePaused() { h.releaseOnce.Do(func() { close(h.release) }) }

// withHeader sets one request header on the harness GET.
func withHeader(name, value string) func(*http.Request) {
	return func(req *http.Request) { req.Header.Set(name, value) }
}

// fetch runs a GET, changed by mutate when non-nil, on its own goroutine and never calls FailNow; the
// body is drained and closed.
func (h *lateMissHarness) fetch(t *testing.T, ctx context.Context, mutate func(*http.Request)) <-chan lateMissResult {
	t.Helper()
	req := requestWith(t, ctx, lateMissTarget)
	if mutate != nil {
		mutate(req)
	}
	out := make(chan lateMissResult, 1)
	go func() {
		resp, err := h.transport.RoundTrip(req)
		if err != nil {
			out <- lateMissResult{err: fmt.Errorf("round trip: %w", err)}
			return
		}
		data, readErr := io.ReadAll(resp.Body)
		closeErr := resp.Body.Close()
		if drainErr := errors.Join(readErr, closeErr); drainErr != nil {
			out <- lateMissResult{err: fmt.Errorf("drain body: %w", drainErr)}
			return
		}
		out <- lateMissResult{status: resp.Header.Get("X-Httpcache-Status"), body: string(data)}
	}()
	return out
}

// startPaused issues the marked request and waits until the seam holds it before the shared flight.
func (h *lateMissHarness) startPaused(t *testing.T, ctx context.Context, mutate func(*http.Request)) <-chan lateMissResult {
	t.Helper()
	first := h.fetch(t, context.WithValue(ctx, lateMissPausedKey{}, true), mutate)
	select {
	case <-h.reached:
	case res := <-first:
		require.FailNow(t, "paused request finished before the seam", "err=%v status=%q", res.err, res.status)
	case <-time.After(lateMissWait):
		require.FailNow(t, "timed out waiting for the paused request to reach the seam")
	}
	require.Zero(t, h.origin.Load(), "paused request must not reach the origin yet")
	return first
}

func lateMissResultOf(t *testing.T, name string, ch <-chan lateMissResult) lateMissResult {
	t.Helper()
	select {
	case res := <-ch:
		return res
	case <-time.After(lateMissWait):
		require.FailNow(t, "timed out waiting for "+name)
		return lateMissResult{}
	}
}

func lateMissAwait(t *testing.T, name string, ch <-chan lateMissResult) lateMissResult {
	t.Helper()
	res := lateMissResultOf(t, name, ch)
	require.NoError(t, res.err, name)
	return res
}

// A request that missed, then stalled while a competitor published a fresh response, must serve that response.
func TestLateCacheMissReusesPublishedResponse(t *testing.T) {
	t.Parallel()
	h := newLateMissHarness(t, nil)
	first := h.startPaused(t, t.Context(), nil)

	second := lateMissAwait(t, "second request", h.fetch(t, t.Context(), nil))
	assert.Equal(t, "payload", second.body)
	assert.Equal(t, "MISS", second.status)
	require.EqualValues(t, 1, h.origin.Load(), "second request fetches the origin once")

	third := lateMissAwait(t, "third request", h.fetch(t, t.Context(), nil))
	assert.Equal(t, "HIT", third.status)
	require.EqualValues(t, 1, h.origin.Load(), "third request is served from the fresh cache")

	h.releasePaused()
	late := lateMissAwait(t, "paused request", first)
	assert.Equal(t, "payload", late.body)
	assert.Equal(t, "HIT", late.status)
	assert.EqualValues(t, 1, h.origin.Load(), "late cache miss fetched the origin again instead of reusing the published response")
}

// Without a competing publication the paused request takes the normal upstream path exactly once.
func TestLateCacheMissWithoutPublicationFetchesOnce(t *testing.T) {
	t.Parallel()
	h := newLateMissHarness(t, nil)
	first := h.startPaused(t, t.Context(), nil)

	h.releasePaused()
	res := lateMissAwait(t, "paused request", first)
	assert.Equal(t, "payload", res.body)
	assert.Equal(t, "MISS", res.status)
	assert.EqualValues(t, 1, h.origin.Load(), "origin fetches")
	assert.EqualValues(t, 1, h.seam.Load(), "upstream entries without a publication")
}

// A competitor's response for another Vary variant must not serve the late request; the retry misses and fetches.
func TestLateCacheMissKeepsVaryIsolation(t *testing.T) {
	t.Parallel()
	h := newLateMissHarness(t, func(req *http.Request) *http.Response {
		return response(http.StatusOK, "payload-"+req.Header.Get("Accept"), "Cache-Control", "max-age=60", "Vary", "Accept")
	})
	first := h.startPaused(t, t.Context(), withHeader("Accept", "a"))

	other := lateMissAwait(t, "competing variant", h.fetch(t, t.Context(), withHeader("Accept", "b")))
	assert.Equal(t, "payload-b", other.body)

	h.releasePaused()
	late := lateMissAwait(t, "paused request", first)
	assert.Equal(t, "payload-a", late.body)
	assert.Equal(t, "MISS", late.status)
	assert.EqualValues(t, 2, h.origin.Load(), "each variant fetches the origin once")
}

// A late request canceled after a competitor published must fail as canceled, not be served by the retry.
func TestLateCacheMissHonoursCancellation(t *testing.T) {
	t.Parallel()
	h := newLateMissHarness(t, nil)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	first := h.startPaused(t, ctx, nil)

	lateMissAwait(t, "competing request", h.fetch(t, t.Context(), nil))
	cancel()
	res := lateMissResultOf(t, "paused request", first)
	require.ErrorIs(t, res.err, context.Canceled)
	assert.EqualValues(t, 1, h.origin.Load(), "origin fetches")
}

// A competitor's non-storable response publishes nothing, so the late request fetches the origin itself.
func TestLateCacheMissAfterNonStorableResponseFetches(t *testing.T) {
	t.Parallel()
	h := newLateMissHarness(t, func(*http.Request) *http.Response {
		return response(http.StatusOK, "payload", "Cache-Control", "no-store")
	})
	first := h.startPaused(t, t.Context(), nil)

	lateMissAwait(t, "competing request", h.fetch(t, t.Context(), nil))
	h.releasePaused()
	late := lateMissAwait(t, "paused request", first)
	assert.Equal(t, "payload", late.body)
	assert.Equal(t, "MISS", late.status)
	assert.EqualValues(t, 2, h.origin.Load(), "each non-storable miss fetches the origin")
	assert.EqualValues(t, 2, h.seam.Load(), "upstream entries without a publication")
}

// preconditionOrigin fails every precondition, so the late request's body shows whether the origin answered it.
func preconditionOrigin(req *http.Request) *http.Response {
	if req.Header.Get("If-Match") != "" || req.Header.Get("If-Unmodified-Since") != "" {
		return response(http.StatusPreconditionFailed, "precondition failed")
	}
	return response(http.StatusOK, "payload", "Cache-Control", "max-age=60", "ETag", `"v2"`)
}

// A late request with a precondition the engine's fresh hit does not evaluate must get the origin's answer.
func TestLateCacheMissLeavesPreconditionsToOrigin(t *testing.T) {
	t.Parallel()
	cases := []struct{ header, value string }{
		{"If-Match", `"v1"`},
		{"If-Unmodified-Since", "Mon, 30 Nov 2026 00:00:00 GMT"},
	}
	for _, tc := range cases {
		t.Run(tc.header, func(t *testing.T) {
			t.Parallel()
			h := newLateMissHarness(t, preconditionOrigin)
			first := h.startPaused(t, t.Context(), withHeader(tc.header, tc.value))

			lateMissAwait(t, "competing request", h.fetch(t, t.Context(), nil))
			h.releasePaused()
			late := lateMissAwait(t, "paused request", first)
			assert.Equal(t, "precondition failed", late.body)
			assert.EqualValues(t, 2, h.origin.Load(), "the conditional request fetches the origin")
		})
	}
}

// HEAD and ranged GET never hit the engine's cache, so a publication must not send them through it twice.
func TestLateCacheMissLeavesUncachedLookupsToUpstream(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		mutate func(*http.Request)
	}{
		{"HEAD", func(req *http.Request) { req.Method = http.MethodHead }},
		{"Range", withHeader("Range", "bytes=0-3")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newLateMissHarness(t, nil)
			first := h.startPaused(t, t.Context(), tc.mutate)

			lateMissAwait(t, "competing request", h.fetch(t, t.Context(), nil))
			h.releasePaused()
			lateMissAwait(t, "paused request", first)
			assert.EqualValues(t, 2, h.origin.Load(), "origin fetches")
			assert.EqualValues(t, 2, h.seam.Load(), "upstream entries: competitor plus one for the late request")
		})
	}
}
