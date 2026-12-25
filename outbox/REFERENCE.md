<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Reference — outbox/

## CloudEvents envelope

```go
err := outbox.AddEvent(ctx, tx, "job.completed", job, outbox.Envelope{
    Source: "/vmafx/controller", Subject: "job/42", Tenant: "acme",
    DataSchema: "https://schemas.example.com/job.json",
})
ce, err := ev.CloudEvent("/vmafx/controller") // default source for rows without one
```

- `Add` = `AddEvent` with empty `Envelope`.
- `event_id`: UUID, assigned once at insert (`gen_random_uuid()`) or from
 `Envelope.EventID` (canonicalised; duplicate -> unique violation). Same id on
 every retry/replay -> CloudEvents `id` + NATS `Nats-Msg-Id`.
- Trace: empty `TraceParent` -> W3C trace context of ctx span
 (`propagation.TraceContext`). Travels as `traceparent`/`tracestate`
 extensions. `Tenant` -> `tenant` extension (`outbox.TenantExtension`).
- Mapping: kind -> `type`, created_at -> `time`, payload -> data
 (`application/json`).
- Invalid envelope -> `ErrInvalidEnvelope` before insert; attribute named by
 `*cloudevents.AttributeError` in chain.
- Publishing: CDC sinks `NewNATSCloudEventSink` / `NewKafkaCloudEventSink`
 (`outbox/cdc`). Polling drainer hands `Event` to River dispatcher; worker
 may publish `ev.CloudEvent(...)` via `nats.Client.PublishCloudEvent`.

## Migration

`outbox/migrations/` ships schema as golang-migrate pairs. Wire
via `dbmigrate.Options{}.WithFS(outbox.MigrationsFS)` or copy SQL
into app's own migrations directory.

- `20261007000003_outbox_cloudevents` adds `event_id`, `source`, `subject`,
 `data_schema`, `tenant`, `traceparent`, `tracestate` + unique index on
 `event_id`. Apply before deploying code that calls `Add`/`Pending`.
 Volatile default rewrites existing rows under exclusive lock.

## Dispatcher contract

```go
func dispatcher(
    ctx context.Context,
    ev outbox.Event,
) (river.JobArgs, *river.InsertOpts, error) {
    switch ev.Kind {
    case "order.created":
        var a OrderCreatedArgs
        if err := outbox.Unmarshal(ev, &a); err != nil { return nil, nil, err }
        return a, nil, nil
    default:
        return nil, nil, fmt.Errorf("unknown kind %q", ev.Kind)
    }
}
```

Returning `(nil, nil, nil)` drops event (marks dispatched without
enqueuing). Useful for events whose downstream no longer cares.
