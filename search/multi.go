// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package search

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"

	"github.com/plurano/golusoris/core/validate"
)

// ErrAllBackendsFailed is returned by [MultiSearcher.Search] when every
// backend errored and the tolerance policy did not salvage any results.
var ErrAllBackendsFailed = errors.New("search: all backends failed")

// MultiSearcher fans a [Query] out to N [Searcher]s concurrently and merges
// their [Results] into one. Hits are deduplicated by document ID, keeping the
// hit with the best (highest) score; the merged hits are then sorted by score
// descending so the strongest matches lead.
//
// Per-backend errors are tolerated: a backend that fails is skipped and its
// error recorded. Search only returns an error when every backend failed
// (wrapping [ErrAllBackendsFailed]); a partial failure still yields the hits
// from the backends that succeeded. Set [WithFailFast] to instead fail the
// whole query as soon as any backend errors.
//
// The fan-out is bounded: at most [DefaultMaxFanOut] backends are queried at
// once, or as many as [WithMaxFanOut] allows. Registering more backends
// therefore lengthens the query, it does not widen the concurrency.
type MultiSearcher struct {
	backends  []Searcher
	failFast  bool
	maxFanOut int
}

// DefaultMaxFanOut is how many backends a [MultiSearcher] queries at once when
// [WithMaxFanOut] is not given. The fan-out is bounded on purpose (HISS-06):
// without a ceiling the live goroutine — and therefore open-connection — count
// would be whatever len(backends) happens to be at the call site.
const DefaultMaxFanOut = 8

// MultiOption configures a [MultiSearcher].
type MultiOption func(*MultiSearcher)

// WithFailFast makes the [MultiSearcher] return the first backend error instead
// of tolerating partial failure. Off by default (error-tolerant).
func WithFailFast() MultiOption {
	return func(m *MultiSearcher) { m.failFast = true }
}

// WithMaxFanOut bounds how many backends are queried concurrently. n <= 0 is
// ignored, keeping [DefaultMaxFanOut]. A value above the backend count costs
// nothing: the pool is clamped to the number of backends.
func WithMaxFanOut(n int) MultiOption {
	return func(m *MultiSearcher) {
		if n > 0 {
			m.maxFanOut = n
		}
	}
}

// NewMultiSearcher returns a [MultiSearcher] over backends. nil backends are
// ignored, so a gated-off [Searcher] (see [Gate]) can be passed through
// unconditionally.
func NewMultiSearcher(backends []Searcher, opts ...MultiOption) *MultiSearcher {
	kept := make([]Searcher, 0, len(backends))
	for _, b := range backends {
		if !validate.IsNil(b) {
			kept = append(kept, b)
		}
	}
	m := &MultiSearcher{backends: kept, maxFanOut: DefaultMaxFanOut}
	for _, opt := range opts {
		if opt != nil {
			opt(m)
		}
	}
	return m
}

// backendResult pairs a backend's outcome with its index for deterministic
// error reporting.
type backendResult struct {
	idx     int
	results Results
	err     error
}

// Search implements [Searcher]. It queries every backend concurrently and
// merges the results. See [MultiSearcher] for the dedup, scoring, and error
// semantics.
func (m *MultiSearcher) Search(ctx context.Context, collection string, q Query) (Results, error) {
	if len(m.backends) == 0 {
		return Results{}, nil
	}

	out := m.fanOut(ctx, collection, q)

	merged := newHitMerger()
	var took int
	var errs []error
	var succeeded int
	for _, r := range out {
		if r.err != nil {
			errs = append(errs, fmt.Errorf("backend %d: %w", r.idx, r.err))
			continue
		}
		succeeded++
		merged.add(r.results.Hits)
		if r.results.Took > took {
			took = r.results.Took
		}
	}

	if succeeded == 0 {
		return Results{}, fmt.Errorf("%w: %w", ErrAllBackendsFailed, errors.Join(errs...))
	}

	hits := merged.sorted()
	hits = paginate(hits, q.Offset, q.Limit)
	return Results{Hits: hits, Total: int64(merged.len()), Took: took}, nil
}

// fanOut runs every backend's Search concurrently and returns the per-backend
// outcomes in backend order.
func (m *MultiSearcher) fanOut(ctx context.Context, collection string, q Query) []backendResult {
	if m.failFast {
		return m.fanOutFailFast(ctx, collection, q)
	}
	return m.fanOutAll(ctx, collection, q)
}

func (m *MultiSearcher) fanOutAll(ctx context.Context, collection string, q Query) []backendResult {
	out := make([]backendResult, len(m.backends))
	// Bounded fan-out (HISS-06): the send blocks the spawning loop once the
	// pool is full, so at most fanOutLimit backends are in flight regardless
	// of how many backends the caller registered.
	sem := make(chan struct{}, m.fanOutLimit())
	var wg sync.WaitGroup
	wg.Add(len(m.backends))
	for i, b := range m.backends {
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			res, err := b.Search(ctx, collection, q)
			out[i] = backendResult{idx: i, results: res, err: err}
		}()
	}
	wg.Wait()
	return out
}

func (m *MultiSearcher) fanOutFailFast(ctx context.Context, collection string, q Query) []backendResult {
	if err := ctx.Err(); err != nil {
		return []backendResult{{idx: -1, err: err}}
	}
	fanCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	results := make(chan backendResult, len(m.backends))
	workers := m.fanOutLimit()
	sem := make(chan struct{}, workers)
	for worker := range workers {
		sem <- struct{}{}
		go func() {
			defer func() { <-sem }()
			m.searchWorker(fanCtx, collection, q, worker, workers, results)
		}()
	}

	out := make([]backendResult, len(m.backends))
	for range len(m.backends) {
		select {
		case <-ctx.Done():
			return []backendResult{{idx: -1, err: ctx.Err()}}
		case result := <-results:
			if result.err != nil {
				cancel()
				return []backendResult{result}
			}
			out[result.idx] = result
		}
	}
	return out
}

func (m *MultiSearcher) searchWorker(
	ctx context.Context,
	collection string,
	q Query,
	start int,
	stride int,
	results chan<- backendResult,
) {
	for idx := start; idx < len(m.backends); idx += stride {
		if ctx.Err() != nil {
			return
		}
		result, err := m.backends[idx].Search(ctx, collection, q)
		results <- backendResult{idx: idx, results: result, err: err}
		if err != nil {
			return
		}
	}
}

// fanOutLimit is the size of the fan-out semaphore: the configured bound,
// clamped to at least one slot and to at most the number of backends (a pool
// larger than the work it gates only wastes a channel buffer).
func (m *MultiSearcher) fanOutLimit() int {
	limit := m.maxFanOut
	if limit <= 0 {
		limit = DefaultMaxFanOut
	}
	if limit > len(m.backends) {
		limit = len(m.backends)
	}
	if limit < 1 {
		limit = 1
	}
	return limit
}

// hitMerger deduplicates hits by document ID, keeping the highest-scoring hit
// per ID. Hits without an ID are kept as-is (they can't be deduped).
type hitMerger struct {
	byID  map[string]Hit
	order []string // insertion order of IDs for stable output
	noID  []Hit
}

func newHitMerger() *hitMerger {
	return &hitMerger{byID: map[string]Hit{}}
}

func (h *hitMerger) add(hits []Hit) {
	for _, hit := range hits {
		id := hitID(hit)
		if id == "" {
			h.noID = append(h.noID, hit)
			continue
		}
		prev, ok := h.byID[id]
		if !ok {
			h.byID[id] = hit
			h.order = append(h.order, id)
			continue
		}
		if hit.Score > prev.Score {
			h.byID[id] = hit
		}
	}
}

func (h *hitMerger) len() int {
	return len(h.order) + len(h.noID)
}

// sorted returns the merged hits ordered by score descending, with ties broken
// by document ID for determinism. Hits without an ID follow, in insertion order.
func (h *hitMerger) sorted() []Hit {
	merged := make([]Hit, 0, h.len())
	for _, id := range h.order {
		merged = append(merged, h.byID[id])
	}
	sort.SliceStable(merged, func(i, j int) bool {
		if merged[i].Score != merged[j].Score {
			return merged[i].Score > merged[j].Score
		}
		return hitID(merged[i]) < hitID(merged[j])
	})
	merged = append(merged, h.noID...)
	return merged
}

// hitID extracts the document's "id" field as a string, or "" if absent.
func hitID(h Hit) string {
	id, _ := h.Document["id"].(string)
	return id
}

// paginate applies offset and limit to an already-merged hit slice. A zero or
// negative limit means no limit.
func paginate(hits []Hit, offset, limit int) []Hit {
	if offset > 0 {
		if offset >= len(hits) {
			return nil
		}
		hits = hits[offset:]
	}
	if limit > 0 && len(hits) > limit {
		hits = hits[:limit]
	}
	return hits
}

// --- enabled gate ---

// disabledBackend is a no-op [Backend] for a configured-off search. Search
// returns empty [Results]; every indexing method is a no-op that succeeds. It
// lets callers keep a non-nil [Backend] in the graph without branching on
// whether search is enabled.
type disabledBackend struct{}

// Search implements [Searcher]; it always returns empty results and no error.
func (disabledBackend) Search(_ context.Context, _ string, _ Query) (Results, error) {
	return Results{}, nil
}

// CreateCollection implements [Indexer] as a no-op.
func (disabledBackend) CreateCollection(_ context.Context, _ Schema) error { return nil }

// DeleteCollection implements [Indexer] as a no-op.
func (disabledBackend) DeleteCollection(_ context.Context, _ string) error { return nil }

// Index implements [Indexer] as a no-op.
func (disabledBackend) Index(_ context.Context, _ string, _ []Document) error { return nil }

// Delete implements [Indexer] as a no-op.
func (disabledBackend) Delete(_ context.Context, _ string, _ []string) error { return nil }

// Disabled returns a no-op [Backend] that yields empty results and silently
// drops writes. Use it where a [Backend] is required but search is turned off
// by configuration.
func Disabled() Backend {
	return disabledBackend{}
}

// Gate returns b when enabled, or a no-op [Disabled] backend when not. It lets
// search-backend selection be gated by an "enabled" flag without the caller
// having to nil-check or branch at every call site.
func Gate(b Backend, enabled bool) Backend {
	if enabled && !validate.IsNil(b) {
		return b
	}
	return Disabled()
}
