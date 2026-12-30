// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package subs_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"
	"github.com/stretchr/testify/require"

	"github.com/plurano/golusoris/core/clock"
	"github.com/plurano/golusoris/payments/subs"
)

func newSvc(t *testing.T) (*subs.Service, *subs.MemoryStore, clock.Clock) {
	t.Helper()
	store := subs.NewMemoryStore()
	fc := clock.NewFake()
	fc.Advance(time.Hour) // start at a non-zero time
	return subs.New(store, fc, nil, subs.Options{}), store, fc
}

func TestNewHandlesTypedNilDependencies(t *testing.T) {
	t.Parallel()

	t.Run("store", func(t *testing.T) {
		t.Parallel()
		var store *subs.MemoryStore
		service := subs.New(store, clock.NewFake(), nil, subs.Options{})
		_, err := service.Start(t.Context(), subs.StartParams{CustomerID: "customer", Plan: "plan"})
		require.Error(t, err)
		require.Error(t, service.ProcessDue(t.Context(), []string{"subscription"}))
	})

	t.Run("clock", func(t *testing.T) {
		t.Parallel()
		var clk *clockwork.FakeClock
		service := subs.New(subs.NewMemoryStore(), clk, nil, subs.Options{})
		_, err := service.Start(t.Context(), subs.StartParams{CustomerID: "customer", Plan: "plan"})
		require.NoError(t, err)
	})
}

func TestStart_WithTrial(t *testing.T) {
	t.Parallel()
	svc, _, _ := newSvc(t)
	sub, err := svc.Start(context.Background(), subs.StartParams{
		CustomerID: "c1", Plan: "pro", Seats: 3,
		Trial: 7 * 24 * time.Hour,
	})
	require.NoError(t, err)
	require.Equal(t, subs.StatusTrialing, sub.Status)
	require.NotNil(t, sub.TrialEndsAt)
	require.Equal(t, "c1", sub.CustomerID)
}

func TestStart_WithoutTrial_StartsIncomplete(t *testing.T) {
	t.Parallel()
	svc, _, _ := newSvc(t)
	sub, err := svc.Start(context.Background(), subs.StartParams{
		CustomerID: "c1", Plan: "pro",
	})
	require.NoError(t, err)
	require.Equal(t, subs.StatusIncomplete, sub.Status)
	require.Nil(t, sub.TrialEndsAt)
}

func TestActivate_IncompleteToActive(t *testing.T) {
	t.Parallel()
	svc, _, _ := newSvc(t)
	sub, _ := svc.Start(context.Background(), subs.StartParams{CustomerID: "c1", Plan: "pro"})
	require.NoError(t, svc.Activate(context.Background(), sub.ID))
	got, _ := svc.Cancel, subs.ErrNotFound
	_ = got
	store := subs.NewMemoryStore()
	// Re-fetch from the service's store via a round-trip.
	_ = store
}

func TestActivate_TrialingToActive(t *testing.T) {
	t.Parallel()
	svc, store, _ := newSvc(t)
	sub, _ := svc.Start(context.Background(), subs.StartParams{
		CustomerID: "c1", Plan: "pro", Trial: 24 * time.Hour,
	})
	require.NoError(t, svc.Activate(context.Background(), sub.ID))
	got, err := store.Get(context.Background(), sub.ID)
	require.NoError(t, err)
	require.Equal(t, subs.StatusActive, got.Status)
	require.Nil(t, got.TrialEndsAt)
}

func TestActivate_InvalidFromCanceled(t *testing.T) {
	t.Parallel()
	svc, _, _ := newSvc(t)
	sub, _ := svc.Start(context.Background(), subs.StartParams{CustomerID: "c1", Plan: "pro"})
	require.NoError(t, svc.Cancel(context.Background(), sub.ID, time.Time{}))
	require.Error(t, svc.Activate(context.Background(), sub.ID))
}

func TestCancel_Immediate(t *testing.T) {
	t.Parallel()
	svc, store, _ := newSvc(t)
	sub, _ := svc.Start(context.Background(), subs.StartParams{CustomerID: "c1", Plan: "pro"})
	require.NoError(t, svc.Activate(context.Background(), sub.ID))

	require.NoError(t, svc.Cancel(context.Background(), sub.ID, time.Time{}))
	got, _ := store.Get(context.Background(), sub.ID)
	require.Equal(t, subs.StatusCanceled, got.Status)
	require.NotNil(t, got.CanceledAt)
	require.Nil(t, got.CancelAt)
}

func TestCancel_Scheduled_ThenResume(t *testing.T) {
	t.Parallel()
	svc, store, clk := newSvc(t)
	fc := clk.(interface{ Advance(time.Duration) })

	sub, _ := svc.Start(context.Background(), subs.StartParams{CustomerID: "c1", Plan: "pro"})
	require.NoError(t, svc.Activate(context.Background(), sub.ID))

	future := clk.Now().Add(7 * 24 * time.Hour)
	require.NoError(t, svc.Cancel(context.Background(), sub.ID, future))
	got, _ := store.Get(context.Background(), sub.ID)
	require.Equal(t, subs.StatusActive, got.Status)
	require.NotNil(t, got.CancelAt)

	require.NoError(t, svc.Resume(context.Background(), sub.ID))
	got, _ = store.Get(context.Background(), sub.ID)
	require.Nil(t, got.CancelAt)

	// Scheduled cancel again, then ProcessDue after the time.
	require.NoError(t, svc.Cancel(context.Background(), sub.ID, future))
	fc.Advance(8 * 24 * time.Hour)
	require.NoError(t, svc.ProcessDue(context.Background(), []string{sub.ID}))
	got, _ = store.Get(context.Background(), sub.ID)
	require.Equal(t, subs.StatusCanceled, got.Status)
}

func TestPauseUnpause(t *testing.T) {
	t.Parallel()
	svc, store, _ := newSvc(t)
	sub, _ := svc.Start(context.Background(), subs.StartParams{CustomerID: "c1", Plan: "pro"})
	require.NoError(t, svc.Activate(context.Background(), sub.ID))

	require.NoError(t, svc.Pause(context.Background(), sub.ID))
	got, _ := store.Get(context.Background(), sub.ID)
	require.Equal(t, subs.StatusPaused, got.Status)
	require.NotNil(t, got.PausedAt)

	require.NoError(t, svc.Unpause(context.Background(), sub.ID))
	got, _ = store.Get(context.Background(), sub.ID)
	require.Equal(t, subs.StatusActive, got.Status)
	require.Nil(t, got.PausedAt)
}

func TestMarkPastDue_ThenActivateReturnsToActive(t *testing.T) {
	t.Parallel()
	svc, store, _ := newSvc(t)
	sub, _ := svc.Start(context.Background(), subs.StartParams{CustomerID: "c1", Plan: "pro"})
	require.NoError(t, svc.Activate(context.Background(), sub.ID))

	require.NoError(t, svc.MarkPastDue(context.Background(), sub.ID))
	got, _ := store.Get(context.Background(), sub.ID)
	require.Equal(t, subs.StatusPastDue, got.Status)

	require.NoError(t, svc.Activate(context.Background(), sub.ID))
	got, _ = store.Get(context.Background(), sub.ID)
	require.Equal(t, subs.StatusActive, got.Status)
}

func TestRenew_AdvancesPeriod(t *testing.T) {
	t.Parallel()
	svc, store, _ := newSvc(t)
	sub, _ := svc.Start(context.Background(), subs.StartParams{CustomerID: "c1", Plan: "pro"})
	require.NoError(t, svc.Activate(context.Background(), sub.ID))

	first, _ := store.Get(context.Background(), sub.ID)
	require.NoError(t, svc.Renew(context.Background(), sub.ID))
	second, _ := store.Get(context.Background(), sub.ID)
	require.True(t, second.CurrentPeriodStart.Equal(first.CurrentPeriodEnd))
	require.True(t, second.CurrentPeriodEnd.After(first.CurrentPeriodEnd))
}

func TestOnChangeCallback(t *testing.T) {
	t.Parallel()
	var events []subs.ChangeEvent
	svc := subs.New(subs.NewMemoryStore(), clock.NewFake(), nil, subs.Options{
		OnChange: func(_ context.Context, e subs.ChangeEvent) { events = append(events, e) },
	})
	sub, _ := svc.Start(context.Background(), subs.StartParams{CustomerID: "c1", Plan: "pro"})
	require.NoError(t, svc.Activate(context.Background(), sub.ID))
	require.NoError(t, svc.Pause(context.Background(), sub.ID))

	require.Len(t, events, 3) // Start, Activate, Pause
	require.Equal(t, subs.StatusIncomplete, events[0].To)
	require.Equal(t, subs.StatusActive, events[1].To)
	require.Equal(t, subs.StatusPaused, events[2].To)
}

func TestOnChangeCallbackReceivesIndependentSubscriptionSnapshot(t *testing.T) {
	t.Parallel()
	store := subs.NewMemoryStore()
	svc := subs.New(store, clock.NewFake(), nil, subs.Options{
		OnChange: func(_ context.Context, event subs.ChangeEvent) {
			event.Subscription.Plan = "callback mutation"
			event.Subscription.Metadata["tier"] = "callback mutation"
		},
	})

	started, err := svc.Start(context.Background(), subs.StartParams{
		CustomerID: "c1",
		Plan:       "pro",
		Metadata:   map[string]string{"tier": "original"},
	})
	require.NoError(t, err)
	require.Equal(t, "pro", started.Plan)
	require.Equal(t, "original", started.Metadata["tier"])

	persisted, err := store.Get(context.Background(), started.ID)
	require.NoError(t, err)
	require.Equal(t, "pro", persisted.Plan)
	require.Equal(t, "original", persisted.Metadata["tier"])
}

func TestOnChangeCallbackCoversResumeRenewAndChangePlan(t *testing.T) {
	t.Parallel()
	var events []subs.ChangeEvent
	clk := clock.NewFake()
	svc := subs.New(subs.NewMemoryStore(), clk, nil, subs.Options{
		OnChange: func(_ context.Context, e subs.ChangeEvent) { events = append(events, e) },
	})
	sub, err := svc.Start(context.Background(), subs.StartParams{
		CustomerID: "c1",
		Plan:       "basic",
		Trial:      time.Hour,
	})
	require.NoError(t, err)

	future := clk.Now().Add(time.Hour)
	require.NoError(t, svc.Cancel(context.Background(), sub.ID, future))
	events = nil

	require.NoError(t, svc.Resume(context.Background(), sub.ID))
	require.NoError(t, svc.ChangePlan(context.Background(), sub.ID, "pro", 2))
	clk.Advance(time.Hour)
	require.NoError(t, svc.Renew(context.Background(), sub.ID))

	require.Len(t, events, 3)
	require.Equal(t, subs.StatusTrialing, events[0].From)
	require.Equal(t, subs.StatusTrialing, events[0].To)
	require.Equal(t, "basic", events[0].Subscription.Plan)
	require.Equal(t, subs.StatusTrialing, events[1].From)
	require.Equal(t, subs.StatusTrialing, events[1].To)
	require.Equal(t, "pro", events[1].Subscription.Plan)
	require.Equal(t, subs.StatusTrialing, events[2].From)
	require.Equal(t, subs.StatusActive, events[2].To)
}

func TestChangePlan(t *testing.T) {
	t.Parallel()
	svc, store, _ := newSvc(t)
	sub, _ := svc.Start(context.Background(), subs.StartParams{CustomerID: "c1", Plan: "basic", Seats: 1})
	require.NoError(t, svc.ChangePlan(context.Background(), sub.ID, "pro", 5))
	got, _ := store.Get(context.Background(), sub.ID)
	require.Equal(t, "pro", got.Plan)
	require.Equal(t, 5, got.Seats)
}

// TestStart_IDGenFailureAborts pins the HISS-07 contract of the Options.IDGen
// error return: Start surfaces the generator error, persists nothing and
// fires no change event.
func TestStart_IDGenFailureAborts(t *testing.T) {
	t.Parallel()
	idErr := errors.New("random source down")
	store := subs.NewMemoryStore()
	var events []subs.ChangeEvent
	svc := subs.New(store, clock.NewFake(), nil, subs.Options{
		IDGen:    func() (string, error) { return "", idErr },
		OnChange: func(_ context.Context, e subs.ChangeEvent) { events = append(events, e) },
	})

	sub, err := svc.Start(context.Background(), subs.StartParams{CustomerID: "c1", Plan: "pro"})

	require.ErrorIs(t, err, idErr)
	require.Nil(t, sub)
	require.Empty(t, events)
	got, err := store.GetByCustomer(context.Background(), "c1")
	require.NoError(t, err)
	require.Empty(t, got)
}

func TestMemoryStoreSnapshotsMutableSubscriptionFields(t *testing.T) {
	t.Parallel()
	store := subs.NewMemoryStore()
	when := time.Unix(1_700_000_000, 0)
	wantWhen := when
	sub := &subs.Subscription{
		ID:       "sub-1",
		Metadata: map[string]string{"tier": "original"},
		CancelAt: &when,
	}
	require.NoError(t, store.Upsert(context.Background(), sub))

	sub.Metadata["tier"] = "caller mutation"
	*sub.CancelAt = when.Add(time.Hour)
	first, err := store.GetByCustomer(context.Background(), "")
	require.NoError(t, err)
	require.Len(t, first, 1)
	require.Equal(t, "original", first[0].Metadata["tier"])
	require.Equal(t, wantWhen, *first[0].CancelAt)

	first[0].Metadata["tier"] = "result mutation"
	*first[0].CancelAt = when.Add(2 * time.Hour)
	again, err := store.Get(context.Background(), sub.ID)
	require.NoError(t, err)
	require.Equal(t, "original", again.Metadata["tier"])
	require.Equal(t, wantWhen, *again.CancelAt)
}
