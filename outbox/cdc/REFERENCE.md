<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Reference — outbox/cdc/

## Wiring

```go
fx.New(
    golusoris.Core, golusoris.DB,
    dbcdc.Module,
    cdc.Module,                       // provides *cdc.Drainer, installs handler
    cdc.ProvideSinkFn(func(kc *kafka.Client) cdc.Sink {
        return cdc.NewKafkaSink(kc, "events")
    }),
)
```

```go
type Sink interface { Send(ctx context.Context, ev outbox.Event) error }
```

## CloudEvents sinks

```go
cdc.ProvideSinkFn(func(nc *nats.Client) cdc.Sink {
    return cdc.NewNATSCloudEventSink(nc, "events.jobs", cdc.CloudEventOptions{
        Source: "/vmafx/controller", Mode: cloudevents.ModeBinary,
    })
})
cdc.NewKafkaCloudEventSink(kc, "events", cdc.CloudEventOptions{Source: "/vmafx/controller"})
```
