// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package tiny_test

import (
	"context"
	"log/slog"
	"math"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jonboulle/clockwork"
	"github.com/stretchr/testify/require"

	"github.com/plurano/golusoris/ai/tiny"
	dbmigrate "github.com/plurano/golusoris/db/migrate"
	dbpgx "github.com/plurano/golusoris/db/pgx"
	pgtest "github.com/plurano/golusoris/testutil/pg"
)

// newPGRegistry boots a Postgres container, applies the tiny migrations,
// and returns a PGRegistry on a frozen clock for deterministic CreatedAt.
func newPGRegistry(t *testing.T) (*tiny.PGRegistry, *clockwork.FakeClock) {
	t.Helper()
	pool := pgtest.Start(t)
	applyMigration(t, pool.Config().ConnConfig.ConnString())
	clk := clockwork.NewFakeClockAt(time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC))
	reg, err := tiny.NewPGRegistryWithClock(pool, clk)
	require.NoError(t, err)
	return reg, clk
}

func applyMigration(t *testing.T, dsn string) {
	t.Helper()
	m, err := dbmigrate.New(
		dbmigrate.Options{Path: "migrations"}.WithFS(tiny.MigrationsFS),
		dbpgx.Options{DSN: dsn},
		slog.New(slog.DiscardHandler),
	)
	require.NoError(t, err)
	defer func() { _ = m.Close() }()
	require.NoError(t, m.Up())
}

func sampleJob() tiny.Job {
	return tiny.Job{
		Name:      "support-intent",
		TenantID:  "acme",
		BaseModel: "mediapipe/text_classifier",
		Dataset: tiny.Dataset{
			URI:      "s3://bucket/ds.jsonl",
			Format:   "jsonl",
			Modality: tiny.ModalityText,
			TaskKind: tiny.TaskClassify,
			Examples: 1000,
		},
		Hyperparams: map[string]any{"epochs": float64(3)},
		Tags:        map[string]string{"team": "support"},
	}
}

func sampleModel(name, tenant string) *tiny.Model {
	return &tiny.Model{
		Name:      name,
		TenantID:  tenant,
		JobID:     "job-1",
		URI:       "s3://bucket/m.tflite",
		Format:    tiny.FormatTFLite,
		Modality:  tiny.ModalityText,
		TaskKind:  tiny.TaskClassify,
		BaseModel: "mediapipe/text_classifier",
		Labels:    []string{"billing", "tech", "sales"},
		Metrics:   map[string]float64{"accuracy": 0.93},
		Metadata:  map[string]string{"trainer": "litert"},
	}
}

func TestPGRegistry_SaveGetJob_roundTrip(t *testing.T) {
	t.Parallel()
	reg, clk := newPGRegistry(t)
	ctx := context.Background()

	// Pin a deterministic ID to verify the upserted record.
	job := sampleJob()
	job.ID = "job-fixed"
	require.NoError(t, reg.SaveJob(ctx, &job))

	got, err := reg.GetJob(ctx, "job-fixed")
	require.NoError(t, err)
	require.Equal(t, "support-intent", got.Name)
	require.Equal(t, "acme", got.TenantID)
	require.Equal(t, "mediapipe/text_classifier", got.BaseModel)
	require.Equal(t, "s3://bucket/ds.jsonl", got.Dataset.URI)
	require.Equal(t, tiny.ModalityText, got.Dataset.Modality)
	require.InEpsilon(t, float64(3), got.Hyperparams["epochs"], 1e-9)
	require.Equal(t, "support", got.Tags["team"])
	// pgx scans TIMESTAMPTZ into the local zone; compare the instant.
	require.True(t, clk.Now().Equal(got.CreatedAt))
}

func TestPGRegistry_SaveJobPreservesCreatedAtOnUpdate(t *testing.T) {
	t.Parallel()
	reg, clk := newPGRegistry(t)
	ctx := context.Background()
	job := sampleJob()
	job.ID = "job-update"
	require.NoError(t, reg.SaveJob(ctx, &job))
	createdAt := job.CreatedAt
	clk.Advance(time.Hour)
	update := job
	update.Name = "updated-name"
	update.CreatedAt = time.Time{}
	require.NoError(t, reg.SaveJob(ctx, &update))
	require.True(t, createdAt.Equal(update.CreatedAt))
	stored, err := reg.GetJob(ctx, job.ID)
	require.NoError(t, err)
	require.Equal(t, "updated-name", stored.Name)
	require.True(t, createdAt.Equal(stored.CreatedAt))
}

func TestPGRegistry_GetJob_notFound(t *testing.T) {
	t.Parallel()
	reg, _ := newPGRegistry(t)
	_, err := reg.GetJob(context.Background(), "missing")
	require.ErrorIs(t, err, tiny.ErrNotFound)
}

func TestPGRegistry_SaveModel_assignsMonotonicVersion(t *testing.T) {
	t.Parallel()
	reg, _ := newPGRegistry(t)
	ctx := context.Background()

	m1 := sampleModel("intent", "acme")
	require.NoError(t, reg.SaveModel(ctx, m1))
	require.Equal(t, 1, m1.Version)
	require.NotEmpty(t, m1.ID)

	m2 := sampleModel("intent", "acme")
	require.NoError(t, reg.SaveModel(ctx, m2))
	require.Equal(t, 2, m2.Version)

	// Different name restarts versioning.
	m3 := sampleModel("other", "acme")
	require.NoError(t, reg.SaveModel(ctx, m3))
	require.Equal(t, 1, m3.Version)

	// Different tenant, same name, is isolated.
	m4 := sampleModel("intent", "globex")
	require.NoError(t, reg.SaveModel(ctx, m4))
	require.Equal(t, 1, m4.Version)
}

// TestPGRegistry_SaveModel_explicitVersionCollisionIsError pins the
// documented contrast in [tiny.PGRegistry.SaveModel]: a caller-pinned
// (non-zero) Version is never retried, so a collision on it must surface
// as a genuine error instead of silently reassigning a version.
func TestPGRegistry_SaveModel_explicitVersionCollisionIsError(t *testing.T) {
	t.Parallel()
	reg, _ := newPGRegistry(t)
	ctx := context.Background()

	pinned := sampleModel("intent", "acme")
	pinned.Version = 5
	require.NoError(t, reg.SaveModel(ctx, pinned))

	dup := sampleModel("intent", "acme")
	dup.Version = 5
	err := reg.SaveModel(ctx, dup)
	require.Error(t, err)
	require.ErrorContains(t, err, "insert model")
}

func TestPGRegistry_GetModel_byRefAndLatest(t *testing.T) {
	t.Parallel()
	reg, _ := newPGRegistry(t)
	ctx := context.Background()

	for range 3 {
		require.NoError(t, reg.SaveModel(ctx, sampleModel("intent", "acme")))
	}

	v2, err := reg.GetModel(ctx, tiny.Ref{Name: "intent", TenantID: "acme", Version: 2})
	require.NoError(t, err)
	require.Equal(t, 2, v2.Version)
	require.Equal(t, []string{"billing", "tech", "sales"}, v2.Labels)
	require.InDelta(t, 0.93, v2.Metrics["accuracy"], 1e-6)
	require.Equal(t, "litert", v2.Metadata["trainer"])

	// Version 0 → latest.
	latest, err := reg.GetModel(ctx, tiny.Ref{Name: "intent", TenantID: "acme"})
	require.NoError(t, err)
	require.Equal(t, 3, latest.Version)

	explicitLatest, err := reg.Latest(ctx, "acme", "intent")
	require.NoError(t, err)
	require.Equal(t, 3, explicitLatest.Version)
}

func TestPGRegistry_GetModel_notFound(t *testing.T) {
	t.Parallel()
	reg, _ := newPGRegistry(t)
	ctx := context.Background()
	_, err := reg.GetModel(ctx, tiny.Ref{Name: "x", TenantID: "t", Version: 7})
	require.ErrorIs(t, err, tiny.ErrNotFound)
	_, err = reg.Latest(ctx, "t", "x")
	require.ErrorIs(t, err, tiny.ErrNotFound)
}

func TestPGRegistry_SaveModel_rejectsNilAndEmptyName(t *testing.T) {
	t.Parallel()
	reg, _ := newPGRegistry(t)
	ctx := context.Background()
	require.ErrorContains(t, reg.SaveModel(ctx, nil), "nil model")
	require.ErrorContains(t, reg.SaveModel(ctx, &tiny.Model{}), "Name required")
}

func TestPGRegistry_List_filtersAndOrders(t *testing.T) {
	t.Parallel()
	reg, clk := newPGRegistry(t)
	ctx := context.Background()

	// Two acme/intent versions and one globex/intent, with advancing time
	// so ordering by created_at desc is observable.
	require.NoError(t, reg.SaveModel(ctx, sampleModel("intent", "acme")))
	clk.Advance(time.Hour)
	require.NoError(t, reg.SaveModel(ctx, sampleModel("intent", "acme")))
	clk.Advance(time.Hour)
	require.NoError(t, reg.SaveModel(ctx, sampleModel("intent", "globex")))

	// Tenant filter.
	acme, err := reg.List(ctx, tiny.ListFilter{TenantID: "acme"})
	require.NoError(t, err)
	require.Len(t, acme, 2)
	require.Equal(t, 2, acme[0].Version) // newest first

	// Name + tenant.
	byName, err := reg.List(ctx, tiny.ListFilter{TenantID: "globex", Name: "intent"})
	require.NoError(t, err)
	require.Len(t, byName, 1)

	// TaskKind filter (all are classify).
	classify, err := reg.List(ctx, tiny.ListFilter{TaskKind: tiny.TaskClassify})
	require.NoError(t, err)
	require.Len(t, classify, 3)

	// Wrong task kind → empty.
	gen, err := reg.List(ctx, tiny.ListFilter{TaskKind: tiny.TaskGenerate})
	require.NoError(t, err)
	require.Empty(t, gen)

	// Limit.
	limited, err := reg.List(ctx, tiny.ListFilter{Limit: 1})
	require.NoError(t, err)
	require.Len(t, limited, 1)
}

func TestPGRegistry_SaveModel_concurrentVersionsAreDistinct(t *testing.T) {
	t.Parallel()
	reg, _ := newPGRegistry(t)
	ctx := context.Background()

	const n = 8
	var wg sync.WaitGroup
	versions := make([]int, n)
	errs := make([]error, n)
	for i := range n {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			m := sampleModel("race", "acme")
			if err := reg.SaveModel(ctx, m); err != nil {
				errs[idx] = err
				return
			}
			versions[idx] = m.Version
		}(i)
	}
	wg.Wait()

	seen := map[int]bool{}
	for i := range n {
		require.NoError(t, errs[i])
		require.False(t, seen[versions[i]], "duplicate version %d", versions[i])
		seen[versions[i]] = true
	}
	require.Len(t, seen, n)
}

func TestPGRegistry_NewPGRegistry_rejectsNil(t *testing.T) {
	t.Parallel()
	_, err := tiny.NewPGRegistry(nil)
	require.ErrorContains(t, err, "nil pool")
	_, err = tiny.NewPGRegistryWithClock(nil, clockwork.NewRealClock())
	require.ErrorContains(t, err, "nil pool")
}

type typedNilClock struct{ clockwork.Clock }

func TestPGRegistry_NewPGRegistryWithClockRejectsTypedNil(t *testing.T) {
	t.Parallel()
	var clock *typedNilClock
	_, err := tiny.NewPGRegistryWithClock(&pgxpool.Pool{}, clock)
	require.ErrorContains(t, err, "nil clock")
}

func TestRegistries_RejectInvalidUTF8Metadata(t *testing.T) {
	t.Parallel()
	pgRegistry, err := tiny.NewPGRegistryWithClock(&pgxpool.Pool{}, clockwork.NewFakeClock())
	require.NoError(t, err)

	mutations := map[string]func(*tiny.Job){
		"colliding map key": func(job *tiny.Job) {
			job.Hyperparams = map[string]any{string([]byte{0xff}): "first", "\uFFFD": "second"}
		},
		"nested string": func(job *tiny.Job) {
			job.Hyperparams = map[string]any{"value": string([]byte{0xff})}
		},
		"tag key": func(job *tiny.Job) {
			job.Tags = map[string]string{string([]byte{0xff}): "value"}
		},
		"tag value": func(job *tiny.Job) {
			job.Tags = map[string]string{"key": string([]byte{0xff})}
		},
	}
	registries := map[string]tiny.Registry{
		"memory":   tiny.NewMemoryRegistry(),
		"postgres": pgRegistry,
	}
	for registryName, registry := range registries {
		for mutationName, mutate := range mutations {
			t.Run(registryName+"/"+mutationName, func(t *testing.T) {
				t.Parallel()
				job := sampleJob()
				job.ID = "job-invalid-utf8"
				mutate(&job)
				require.ErrorContains(t, registry.SaveJob(t.Context(), &job), "invalid UTF-8")
			})
		}
	}
}

func TestRegistriesRejectJobSerializedByteOverflow(t *testing.T) {
	t.Parallel()
	pgRegistry, err := tiny.NewPGRegistryWithClock(&pgxpool.Pool{}, clockwork.NewFakeClock())
	require.NoError(t, err)
	for name, registry := range map[string]tiny.Registry{
		"memory": tiny.NewMemoryRegistry(), "postgres": pgRegistry,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			job := jobAtSerializedByteLimit(t)
			job.Dataset.URI += "x"
			require.ErrorContains(
				t, registry.SaveJob(t.Context(), &job), "exceed 1048576 encoded bytes",
			)
		})
	}
}

func TestRegistriesRejectJobValueOverflow(t *testing.T) {
	t.Parallel()
	pgRegistry, err := tiny.NewPGRegistryWithClock(&pgxpool.Pool{}, clockwork.NewFakeClock())
	require.NoError(t, err)
	for name, registry := range map[string]tiny.Registry{
		"memory": tiny.NewMemoryRegistry(), "postgres": pgRegistry,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			job := sampleJob()
			job.Hyperparams = map[string]any{"values": make([]any, 100_000)}
			require.ErrorContains(
				t, registry.SaveJob(t.Context(), &job), "exceeds 100000 nested values",
			)
		})
	}
}

func TestRegistries_RejectMetadataBeyondDepthLimit(t *testing.T) {
	t.Parallel()
	pgRegistry, err := tiny.NewPGRegistryWithClock(&pgxpool.Pool{}, clockwork.NewFakeClock())
	require.NoError(t, err)
	for name, registry := range map[string]tiny.Registry{
		"memory":   tiny.NewMemoryRegistry(),
		"postgres": pgRegistry,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			job := sampleJob()
			job.ID = "job-too-deep"
			job.Hyperparams = nestedMetadata(513)
			require.ErrorContains(t, registry.SaveJob(t.Context(), &job), "exceeds nesting depth 512")
		})
	}
}

func TestMemoryRegistry_AcceptsMetadataAtDepthLimit(t *testing.T) {
	t.Parallel()
	job := sampleJob()
	job.Hyperparams = nestedMetadata(512)
	require.NoError(t, tiny.NewMemoryRegistry().SaveJob(t.Context(), &job))
}

func TestMemoryRegistry_RejectsOversizedNestedMap(t *testing.T) {
	t.Parallel()
	children := make(map[string]any, 100_001)
	for index := range 100_001 {
		children[strconv.Itoa(index)] = nil
	}
	job := sampleJob()
	job.Hyperparams = map[string]any{"nested": children}
	require.ErrorContains(t, tiny.NewMemoryRegistry().SaveJob(t.Context(), &job), "exceeds 100000 nested values")
}

func TestRegistries_RejectInvalidModelJSONValues(t *testing.T) {
	t.Parallel()
	pgRegistry, err := tiny.NewPGRegistryWithClock(&pgxpool.Pool{}, clockwork.NewFakeClock())
	require.NoError(t, err)
	tests := map[string]struct {
		mutate func(*tiny.Model)
		want   string
	}{
		"metadata collision": {
			mutate: func(model *tiny.Model) {
				model.Metadata = map[string]string{string([]byte{0xff}): "first", "\uFFFD": "second"}
			},
			want: "invalid UTF-8",
		},
		"label": {
			mutate: func(model *tiny.Model) { model.Labels = []string{string([]byte{0xff})} },
			want:   "invalid UTF-8",
		},
		"metric key": {
			mutate: func(model *tiny.Model) {
				model.Metrics = map[string]float64{string([]byte{0xff}): 1}
			},
			want: "invalid UTF-8",
		},
		"metric value": {
			mutate: func(model *tiny.Model) { model.Metrics = map[string]float64{"loss": math.NaN()} },
			want:   "non-finite float64",
		},
	}
	for name, registry := range map[string]tiny.Registry{
		"memory":   tiny.NewMemoryRegistry(),
		"postgres": pgRegistry,
	} {
		for testName, test := range tests {
			t.Run(name+"/"+testName, func(t *testing.T) {
				t.Parallel()
				model := sampleModel("invalid-json", "tenant")
				test.mutate(model)
				require.ErrorContains(t, registry.SaveModel(t.Context(), model), test.want)
			})
		}
	}
}

func TestRegistriesRejectModelJSONBounds(t *testing.T) {
	t.Parallel()
	pgRegistry, err := tiny.NewPGRegistryWithClock(&pgxpool.Pool{}, clockwork.NewFakeClock())
	require.NoError(t, err)
	tests := map[string]func(*testing.T) *tiny.Model{
		"byte overflow": func(t *testing.T) *tiny.Model {
			t.Helper()
			model := modelAtJSONByteLimit(t, "model-byte-overflow")
			model.Metadata["payload"] += "x"
			return model
		},
		"value overflow": func(_ *testing.T) *tiny.Model {
			return modelWithMetadataValues("model-value-overflow", 100_001)
		},
	}
	for registryName, registry := range map[string]tiny.Registry{
		"memory": tiny.NewMemoryRegistry(), "postgres": pgRegistry,
	} {
		for testName, build := range tests {
			t.Run(registryName+"/"+testName, func(t *testing.T) {
				t.Parallel()
				err := registry.SaveModel(t.Context(), build(t))
				require.ErrorContains(t, err, "model JSON fields exceed")
			})
		}
	}
}

func TestPGRegistryAcceptsRegistryJSONBoundaries(t *testing.T) {
	t.Parallel()
	reg, _ := newPGRegistry(t)
	job := jobAtSerializedByteLimit(t)
	require.NoError(t, reg.SaveJob(t.Context(), &job))
	valueJob := jobAtJSONValueLimit()
	require.NoError(t, reg.SaveJob(t.Context(), &valueJob))
	require.NoError(t, reg.SaveModel(t.Context(), modelAtJSONByteLimit(t, "model-byte-limit")))
	require.NoError(t, reg.SaveModel(
		t.Context(), modelWithMetadataValues("model-value-limit", 100_000),
	))
}

func nestedMetadata(depth int) map[string]any {
	var value any = "leaf"
	for range depth {
		value = map[string]any{"child": value}
	}
	return value.(map[string]any)
}
