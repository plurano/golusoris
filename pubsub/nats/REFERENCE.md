<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Reference — pubsub/nats/

## Integration tests

`nats_test.go` contains testcontainers-backed tests (require Docker):

| Test | What it asserts |
| --- | --- |
| `TestIntegration_ConnectAndPing` | fx lifecycle connects; `Conn().IsConnected()` is true |
| `TestIntegration_PublishSubscribe` | core pub/sub delivers one message end-to-end |
| `TestIntegration_JetStreamAvailable` | `JetStream()` returns non-nil context |
| `TestIntegration_PublishCloudEventDedupes` | same event id twice -> one stored message per mode; decodes back |
| `TestIntegration_PublishCloudEventWithoutStreamFails` | no bound stream -> PubAck error, not silent success |

Use `testutil/nats.Start(t)` in downstream tests to spin fresh container.
