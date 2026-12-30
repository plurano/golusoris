// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

// Package llm provides a provider-agnostic LLM client interface and an
// HTTP backend compatible with OpenAI-format APIs (OpenAI, Azure OpenAI,
// Ollama, LM Studio, Groq, Mistral, …).
//
// For provider-specific features (Anthropic thinking, tool use, vision),
// see sub-packages: ai/llm/anthropic, ai/llm/openai.
//
// Usage:
//
//	client, err := llm.NewOpenAIClient(llm.Config{
//	    BaseURL: "https://api.openai.com/v1",
//	    APIKey:  os.Getenv("OPENAI_API_KEY"),
//	    Model:   "gpt-4o-mini",
//	})
//	if err != nil {
//	    // Handle invalid configuration.
//	}
//
//	resp, err := client.Chat(ctx, []llm.Message{
//	    {Role: llm.RoleUser, Content: "Summarise this article: " + text},
//	})
//
//	for chunk := range client.Stream(ctx, messages) {
//	    fmt.Print(chunk.Content)
//	}
package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"

	gerr "github.com/plurano/golusoris/core/errors"
	httpclient "github.com/plurano/golusoris/httpx/client"
)

// Role is the speaker role in a conversation.
type Role string

// Conversation role constants.
const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

// Message is one turn in a conversation.
type Message struct {
	Role    Role
	Content string
}

// Response is a completed generation.
type Response struct {
	Content      string
	Model        string
	InputTokens  int
	OutputTokens int
}

// Chunk is a streaming delta.
type Chunk struct {
	Content string
	Err     error // non-nil signals stream error; final chunk has empty Content + nil Err
}

// streamBuffer is the channel depth every backend's Stream uses: enough to
// absorb a burst of deltas without the producer blocking on a slow consumer.
const streamBuffer = 32

// DefaultMaxResponseBytes caps one non-streaming provider response at 4 MiB.
const DefaultMaxResponseBytes int64 = 4 << 20

// DefaultMaxErrorBytes caps one provider error response at 64 KiB.
const DefaultMaxErrorBytes int64 = 64 << 10

// DefaultMaxStreamFrameBytes caps one SSE or NDJSON frame at 1 MiB while
// deliberately accepting provider frames larger than Scanner's 64 KiB default.
const DefaultMaxStreamFrameBytes = 1 << 20

// DefaultHTTPTimeout caps one provider request at two minutes.
const DefaultHTTPTimeout = 120 * time.Second

// ErrStreamFrameTooLarge identifies a provider stream frame rejected at its
// configured byte cap.
var ErrStreamFrameTooLarge = errors.New("llm: stream frame exceeds byte cap")

// ErrStreamTruncated identifies a provider stream that reached clean EOF
// without its protocol completion marker.
var ErrStreamTruncated = errors.New("llm: stream ended before protocol terminator")

// HTTPBounds configures transport and response memory limits shared by LLM
// provider clients.
type HTTPBounds struct {
	Timeout             time.Duration
	MaxResponseBytes    int64
	MaxErrorBytes       int64
	MaxStreamFrameBytes int
}

// NormalizeHTTPBounds selects finite defaults and rejects negative or
// sentinel-overflow limits.
func NormalizeHTTPBounds(bounds HTTPBounds) (HTTPBounds, error) {
	if err := validateHTTPBounds(bounds); err != nil {
		return HTTPBounds{}, err
	}
	return defaultHTTPBounds(bounds), nil
}

func validateHTTPBounds(bounds HTTPBounds) error {
	if bounds.Timeout < 0 {
		return errors.New("llm: Timeout must not be negative")
	}
	if bounds.MaxResponseBytes < 0 || bounds.MaxResponseBytes == math.MaxInt64 {
		return errors.New("llm: MaxResponseBytes must be positive and bounded")
	}
	if bounds.MaxErrorBytes < 0 || bounds.MaxErrorBytes == math.MaxInt64 {
		return errors.New("llm: MaxErrorBytes must be positive and bounded")
	}
	if bounds.MaxStreamFrameBytes < 0 || bounds.MaxStreamFrameBytes > math.MaxInt-2 {
		return errors.New("llm: MaxStreamFrameBytes must be positive and bounded")
	}
	return nil
}

func defaultHTTPBounds(bounds HTTPBounds) HTTPBounds {
	if bounds.Timeout == 0 {
		bounds.Timeout = DefaultHTTPTimeout
	}
	if bounds.MaxResponseBytes == 0 {
		bounds.MaxResponseBytes = DefaultMaxResponseBytes
	}
	if bounds.MaxErrorBytes == 0 {
		bounds.MaxErrorBytes = DefaultMaxErrorBytes
	}
	if bounds.MaxStreamFrameBytes == 0 {
		bounds.MaxStreamFrameBytes = DefaultMaxStreamFrameBytes
	}
	return bounds
}

// RunStream is the one goroutine wrapper behind every backend's Stream
// (HISS-19): it hands fn a fresh buffered channel, forwards fn's error as a
// terminal Chunk{Err}, and closes the channel once fn returns. fn must only
// send on ch and return; it must not close it.
func RunStream(fn func(ch chan<- Chunk) error) <-chan Chunk {
	return RunStreamContext(context.Background(), fn)
}

// RunStreamContext is [RunStream] with cancellation-aware terminal delivery.
// Stream producers must use [SendChunk] so caller cancellation also releases a
// producer blocked behind an abandoned output channel.
func RunStreamContext(ctx context.Context, fn func(ch chan<- Chunk) error) <-chan Chunk {
	ch := make(chan Chunk, streamBuffer)
	go func() {
		defer close(ch)
		if err := fn(ch); err != nil {
			if sendErr := SendChunk(ctx, ch, Chunk{Err: err}); sendErr != nil {
				return
			}
		}
	}()
	return ch
}

// SendChunk sends one stream chunk or returns when ctx is cancelled.
func SendChunk(ctx context.Context, ch chan<- Chunk, chunk Chunk) error {
	select {
	case ch <- chunk:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("llm: send stream chunk: %w", ctx.Err())
	}
}

// ScanStreamLines scans bounded newline-delimited provider frames. The visit
// callback returns done=true for a protocol terminator; clean EOF before that
// marker returns [ErrStreamTruncated].
func ScanStreamLines(body io.Reader, maxFrameBytes int, visit func([]byte) (done bool, err error)) error {
	if maxFrameBytes <= 0 || maxFrameBytes > math.MaxInt-2 {
		return errors.New("llm: positive bounded stream frame size is required")
	}
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, min(64<<10, maxFrameBytes+2)), maxFrameBytes+2)
	for scanner.Scan() {
		if len(scanner.Bytes()) > maxFrameBytes {
			return fmt.Errorf("%w: limit %d", ErrStreamFrameTooLarge, maxFrameBytes)
		}
		done, err := visit(scanner.Bytes())
		if err != nil {
			return fmt.Errorf("llm: handle stream frame: %w", err)
		}
		if done {
			return nil
		}
	}
	if err := scanner.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			return fmt.Errorf("%w: limit %d", ErrStreamFrameTooLarge, maxFrameBytes)
		}
		return fmt.Errorf("llm: scan stream: %w", err)
	}
	return ErrStreamTruncated
}

// Settings are the per-request generation knobs an [Option] mutates.
// Backend implementations (OpenAIClient, anthropic, ollama, …) resolve
// Options into a Settings via [Resolve] and then emit the
// backend-specific request shape.
type Settings struct {
	Model       string
	MaxTokens   int
	Temperature float64
	System      string
}

// Option tweaks a single generation.
type Option func(*Settings)

// WithModel overrides the default model for this request.
func WithModel(model string) Option { return func(s *Settings) { s.Model = model } }

// WithMaxTokens sets the maximum output token budget.
func WithMaxTokens(n int) Option { return func(s *Settings) { s.MaxTokens = n } }

// WithTemperature sets sampling temperature (0 = deterministic, 1 = creative).
func WithTemperature(t float64) Option { return func(s *Settings) { s.Temperature = t } }

// WithSystem sets a system prompt that is prepended to the message list.
func WithSystem(prompt string) Option { return func(s *Settings) { s.System = prompt } }

// Resolve collapses a defaults value plus zero or more options into a
// Settings value. Backend clients call this to translate user-supplied
// [Option] values into a concrete per-request configuration. Defaults
// leave Temperature=0 to mean "apply the backend's own default of 1.0
// if caller didn't set one".
func Resolve(defaults Settings, opts []Option) Settings {
	s := defaults
	if s.Temperature == 0 {
		s.Temperature = 1.0
	}
	for _, o := range opts {
		if o != nil {
			o(&s)
		}
	}
	return s
}

// Client is the LLM capability interface.
type Client interface {
	// Chat returns a complete response for the message thread.
	Chat(ctx context.Context, messages []Message, opts ...Option) (Response, error)
	// Stream returns a channel that emits content deltas. The channel is
	// closed when the generation completes or an error occurs.
	Stream(ctx context.Context, messages []Message, opts ...Option) <-chan Chunk
	// Embed returns a vector embedding for text.
	Embed(ctx context.Context, text string) ([]float32, error)
}

// Config configures an OpenAI-compatible HTTP client.
type Config struct {
	// BaseURL is the API root (e.g. "https://api.openai.com/v1").
	BaseURL string
	// APIKey is sent as Bearer token.
	APIKey string
	// Model is the default model name.
	Model string
	// EmbedModel is used for Embed calls. Falls back to Model when empty.
	EmbedModel string
	// Timeout is the HTTP client timeout. Default: 120s.
	Timeout time.Duration
	// HTTPClient supplies transport, redirect, and cookie policy. Constructor
	// clones it and applies Timeout when source timeout is non-positive.
	HTTPClient *http.Client
	// MaxResponseBytes caps each successful non-streaming response. Zero uses
	// [DefaultMaxResponseBytes].
	MaxResponseBytes int64
	// MaxErrorBytes caps each non-success response. Zero uses
	// [DefaultMaxErrorBytes].
	MaxErrorBytes int64
	// MaxStreamFrameBytes caps one SSE frame. Zero uses
	// [DefaultMaxStreamFrameBytes].
	MaxStreamFrameBytes int
}

// OpenAIClient is an HTTP Client implementing the OpenAI chat completions API.
type OpenAIClient struct {
	cfg  Config
	http *http.Client
}

// NewOpenAIClient returns a Client targeting any OpenAI-compatible endpoint.
func NewOpenAIClient(cfg Config) (*OpenAIClient, error) {
	bounds, err := NormalizeHTTPBounds(HTTPBounds{
		Timeout: cfg.Timeout, MaxResponseBytes: cfg.MaxResponseBytes,
		MaxErrorBytes: cfg.MaxErrorBytes, MaxStreamFrameBytes: cfg.MaxStreamFrameBytes,
	})
	if err != nil {
		return nil, err
	}
	cfg.Timeout = bounds.Timeout
	cfg.MaxResponseBytes = bounds.MaxResponseBytes
	cfg.MaxErrorBytes = bounds.MaxErrorBytes
	cfg.MaxStreamFrameBytes = bounds.MaxStreamFrameBytes
	return &OpenAIClient{cfg: cfg, http: httpclient.CloneBounded(cfg.HTTPClient, cfg.Timeout)}, nil
}

// Chat implements [Client].
func (c *OpenAIClient) Chat(ctx context.Context, messages []Message, opts ...Option) (_ Response, err error) {
	o := c.applyOpts(opts)
	body, err := json.Marshal(chatRequest(o.Model, messages, o, false))
	if err != nil {
		return Response{}, fmt.Errorf("llm: marshal: %w", err)
	}

	req, err := c.newRequest(ctx, "/chat/completions", body)
	if err != nil {
		return Response{}, err
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return Response{}, fmt.Errorf("llm: request: %w", err)
	}
	defer func() { gerr.CloseInto(resp.Body, &err, "llm: close chat response body") }()

	if resp.StatusCode != http.StatusOK {
		raw, readErr := httpclient.ReadAllBounded(resp.Body, c.cfg.MaxErrorBytes)
		if readErr != nil {
			return Response{}, fmt.Errorf("llm: HTTP %d error body: %w", resp.StatusCode, readErr)
		}
		return Response{}, fmt.Errorf("llm: HTTP %d: %s", resp.StatusCode, raw)
	}

	var out struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}
	raw, err := httpclient.ReadAllBounded(resp.Body, c.cfg.MaxResponseBytes)
	if err != nil {
		return Response{}, fmt.Errorf("llm: read response: %w", err)
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return Response{}, fmt.Errorf("llm: decode: %w", err)
	}
	content := ""
	if len(out.Choices) > 0 {
		content = out.Choices[0].Message.Content
	}
	return Response{
		Content:      content,
		Model:        out.Model,
		InputTokens:  out.Usage.PromptTokens,
		OutputTokens: out.Usage.CompletionTokens,
	}, nil
}

// Stream implements [Client]. The channel is closed when streaming ends.
func (c *OpenAIClient) Stream(ctx context.Context, messages []Message, opts ...Option) <-chan Chunk {
	o := c.applyOpts(opts)
	return RunStreamContext(ctx, func(ch chan<- Chunk) (err error) {
		resp, err := c.streamRequest(ctx, o, messages)
		if resp != nil {
			defer func() { gerr.CloseInto(resp.Body, &err, "llm: close stream response body") }()
		}
		if err != nil {
			return err
		}
		return emitSSEChunks(ctx, resp.Body, c.cfg.MaxStreamFrameBytes, ch)
	})
}

// streamRequest issues the streaming chat/completions call and validates
// the response status. resp is non-nil whenever a body was obtained
// (including the HTTP-status-error case) so the caller can always close
// it; it is nil only when the request could not be sent at all.
func (c *OpenAIClient) streamRequest(ctx context.Context, o Settings, messages []Message) (*http.Response, error) {
	body, err := json.Marshal(chatRequest(o.Model, messages, o, true))
	if err != nil {
		return nil, fmt.Errorf("llm: marshal: %w", err)
	}
	req, err := c.newRequest(ctx, "/chat/completions", body)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("llm: request: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		raw, readErr := httpclient.ReadAllBounded(resp.Body, c.cfg.MaxErrorBytes)
		if readErr != nil {
			return resp, fmt.Errorf("llm: HTTP %d error body: %w", resp.StatusCode, readErr)
		}
		return resp, fmt.Errorf("llm: HTTP %d: %s", resp.StatusCode, raw)
	}
	return resp, nil
}

// emitSSEChunks scans an OpenAI-format SSE body line by line, forwarding
// each non-empty content delta on ch, until the stream ends or a
// "[DONE]" sentinel line is seen.
func emitSSEChunks(ctx context.Context, body io.Reader, maxFrameBytes int, ch chan<- Chunk) error {
	return ScanStreamLines(body, maxFrameBytes, func(line []byte) (bool, error) {
		content, done, ok, err := parseSSELine(string(line))
		if err != nil {
			return false, err
		}
		if done {
			return true, nil
		}
		if !ok {
			return false, nil
		}
		if content != "" {
			if err := SendChunk(ctx, ch, Chunk{Content: content}); err != nil {
				return false, err
			}
		}
		return false, nil
	})
}

// parseSSELine parses one line of an OpenAI-format SSE stream. done is
// true for the "[DONE]" sentinel line. ok is false for lines the caller
// should skip, such as comments and non-data lines. Malformed data and provider
// error events return an error. When ok is true, content is the delta text
// (possibly empty).
func parseSSELine(line string) (content string, done, ok bool, parseErr error) {
	if !strings.HasPrefix(line, "data: ") {
		return "", false, false, nil
	}
	data := strings.TrimPrefix(line, "data: ")
	if data == "[DONE]" {
		return "", true, false, nil
	}
	if data == "" {
		return "", false, false, nil
	}
	var ev struct {
		Choices []struct {
			Delta struct {
				Content string `json:"content"`
			} `json:"delta"`
		} `json:"choices"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(data), &ev); err != nil {
		return "", false, false, fmt.Errorf("invalid OpenAI stream event: %w", err)
	}
	if ev.Error != nil {
		if ev.Error.Message == "" {
			return "", false, false, errors.New("OpenAI stream provider error")
		}
		return "", false, false, fmt.Errorf("OpenAI stream provider error: %s", ev.Error.Message)
	}
	if len(ev.Choices) == 0 {
		return "", false, true, nil
	}
	return ev.Choices[0].Delta.Content, false, true, nil
}

// Embed implements [Client]. Returns a 1536-dim vector for text-embedding-3-small
// or whatever the configured EmbedModel supports.
func (c *OpenAIClient) Embed(ctx context.Context, text string) (_ []float32, err error) {
	model := c.cfg.EmbedModel
	if model == "" {
		model = c.cfg.Model
	}
	body, err := json.Marshal(map[string]any{
		"model": model,
		"input": text,
	})
	if err != nil {
		return nil, fmt.Errorf("llm: embed marshal: %w", err)
	}
	req, err := c.newRequest(ctx, "/embeddings", body)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("llm: embed request: %w", err)
	}
	defer func() { gerr.CloseInto(resp.Body, &err, "llm: close embed response body") }()

	if resp.StatusCode != http.StatusOK {
		raw, readErr := httpclient.ReadAllBounded(resp.Body, c.cfg.MaxErrorBytes)
		if readErr != nil {
			return nil, fmt.Errorf("llm: embed HTTP %d error body: %w", resp.StatusCode, readErr)
		}
		return nil, fmt.Errorf("llm: embed HTTP %d: %s", resp.StatusCode, raw)
	}
	var out struct {
		Data []struct {
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	raw, err := httpclient.ReadAllBounded(resp.Body, c.cfg.MaxResponseBytes)
	if err != nil {
		return nil, fmt.Errorf("llm: embed read response: %w", err)
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("llm: embed decode: %w", err)
	}
	if len(out.Data) == 0 {
		return nil, errors.New("llm: embed: empty response")
	}
	return out.Data[0].Embedding, nil
}

func (c *OpenAIClient) newRequest(ctx context.Context, path string, body []byte) (*http.Request, error) {
	url := strings.TrimRight(c.cfg.BaseURL, "/") + path
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("llm: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if c.cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	}
	return req, nil
}

func (c *OpenAIClient) applyOpts(opts []Option) Settings {
	return Resolve(Settings{Model: c.cfg.Model}, opts)
}

func chatRequest(model string, messages []Message, s Settings, stream bool) map[string]any {
	msgs := make([]map[string]string, 0, len(messages)+1)
	if s.System != "" {
		msgs = append(msgs, map[string]string{"role": "system", "content": s.System})
	}
	for _, m := range messages {
		msgs = append(msgs, map[string]string{"role": string(m.Role), "content": m.Content})
	}
	req := map[string]any{
		"model":       model,
		"messages":    msgs,
		"temperature": s.Temperature,
		"stream":      stream,
	}
	if s.MaxTokens > 0 {
		req["max_tokens"] = s.MaxTokens
	}
	return req
}
