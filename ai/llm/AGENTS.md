<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Agent guide — ai/llm/

Provider-agnostic LLM interface + OpenAI-compatible HTTP client.

## Client interface

```go
type Client interface {
    Chat(ctx, messages, ...Option) (Response, error)
    Stream(ctx, messages, ...Option) <-chan Chunk
    Embed(ctx, text) ([]float32, error)
}
```

## Stream usage

```go
for chunk := range client.Stream(ctx, messages) {
    if chunk.Err != nil { /* handle */ }
    fmt.Print(chunk.Content)
}
```

Consumer exit before channel close: cancel `ctx`. Producer sends observe
cancellation. Scanner/read failures arrive as terminal `Chunk{Err: err}`.
Clean EOF before the provider terminator, malformed data frames, and provider
error events also arrive as terminal errors; partial content is never success.

## Provider sub-packages

- `ai/llm/anthropic/` — Anthropic Messages API.
- `ai/llm/ollama/` — Ollama native API.
- Provider clients: hand-written, ADR-0026; provider SDKs declined.

## Guardrails

- Message content: sensitive; omit from logs.
- API keys: load through `golusoris/secrets` or environment.
- Streams: drain channel or cancel context.

Full API, config and notes: [REFERENCE.md](REFERENCE.md). Read it before changing this package.
