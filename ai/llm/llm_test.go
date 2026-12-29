// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package llm_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/plurano/golusoris/ai/llm"
)

func TestResolveIgnoresNilOption(t *testing.T) {
	t.Parallel()
	settings := llm.Resolve(llm.Settings{Model: "default"}, []llm.Option{nil})
	if settings.Model != "default" {
		t.Fatalf("Model = %q, want default", settings.Model)
	}
}

func fakeOpenAI(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/embeddings") {
			json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"embedding": []float32{0.1, 0.2, 0.3}},
				},
			})
			return
		}
		// Check for streaming.
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		if stream, _ := req["stream"].(bool); stream {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"Hello\"}}]}\n\n"))
			_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\" World\"}}]}\n\n"))
			_, _ = w.Write([]byte("data: [DONE]\n\n"))
			return
		}
		json.NewEncoder(w).Encode(map[string]any{
			"model": "test-model",
			"choices": []map[string]any{
				{"message": map[string]string{"content": "pong"}},
			},
			"usage": map[string]int{
				"prompt_tokens": 10, "completion_tokens": 1,
			},
		})
	}))
}

func TestChat(t *testing.T) {
	t.Parallel()
	srv := fakeOpenAI(t)
	defer srv.Close()

	client := newOpenAIClient(t, llm.Config{BaseURL: srv.URL, Model: "test"})
	resp, err := client.Chat(context.Background(), []llm.Message{
		{Role: llm.RoleUser, Content: "ping"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Content != "pong" {
		t.Fatalf("expected 'pong', got %q", resp.Content)
	}
	if resp.InputTokens != 10 {
		t.Fatalf("expected 10 input tokens, got %d", resp.InputTokens)
	}
}

func TestStream(t *testing.T) {
	t.Parallel()
	srv := fakeOpenAI(t)
	defer srv.Close()

	client := newOpenAIClient(t, llm.Config{BaseURL: srv.URL, Model: "test"})
	ch := client.Stream(context.Background(), []llm.Message{
		{Role: llm.RoleUser, Content: "hi"},
	})

	var got strings.Builder
	for chunk := range ch {
		if chunk.Err != nil {
			t.Fatal(chunk.Err)
		}
		got.WriteString(chunk.Content)
	}
	if got.String() != "Hello World" {
		t.Fatalf("expected 'Hello World', got %q", got.String())
	}
}

// TestStream_httpError exercises the streamRequest status-check path: a
// non-200 response must surface as a single terminal Err chunk, and must
// not hang the caller waiting for content.
func TestStream_httpError(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte("rate limited"))
	}))
	defer srv.Close()

	client := newOpenAIClient(t, llm.Config{BaseURL: srv.URL, Model: "test"})
	ch := client.Stream(context.Background(), []llm.Message{{Role: llm.RoleUser, Content: "hi"}})

	first, ok := <-ch
	if !ok || first.Err == nil {
		t.Fatalf("first = %+v ok=%v, want a non-nil Err", first, ok)
	}
	if !strings.Contains(first.Err.Error(), "429") {
		t.Fatalf("err = %v, want it to mention HTTP 429", first.Err)
	}
	if _, open := <-ch; open {
		t.Fatal("channel must be closed after the terminal Err chunk")
	}
}

func TestEmbed(t *testing.T) {
	t.Parallel()
	srv := fakeOpenAI(t)
	defer srv.Close()

	client := newOpenAIClient(t, llm.Config{BaseURL: srv.URL, Model: "embed-model"})
	vec, err := client.Embed(context.Background(), "hello")
	if err != nil {
		t.Fatal(err)
	}
	if len(vec) != 3 {
		t.Fatalf("expected 3 dims, got %d", len(vec))
	}
}

func TestOptions(t *testing.T) {
	t.Parallel()
	srv := fakeOpenAI(t)
	defer srv.Close()

	client := newOpenAIClient(t, llm.Config{BaseURL: srv.URL, Model: "default"})
	_, err := client.Chat(
		context.Background(),
		[]llm.Message{{Role: llm.RoleUser, Content: "hi"}},
		llm.WithModel("override"),
		llm.WithMaxTokens(100),
		llm.WithTemperature(0.5),
		llm.WithSystem("You are helpful."),
	)
	if err != nil {
		t.Fatal(err)
	}
}
