// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package log_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"testing"

	"github.com/plurano/golusoris/core/log"
)

func TestJSONFormatProducesJSON(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	l := log.New(log.Options{Format: log.FormatJSON, Level: slog.LevelInfo, Output: &buf})
	l.Info("hello", "k", "v")

	var rec map[string]any
	if err := json.Unmarshal(buf.Bytes(), &rec); err != nil {
		t.Fatalf("output not valid JSON: %v\noutput: %s", err, buf.String())
	}
	if rec["msg"] != "hello" || rec["k"] != "v" {
		t.Errorf("unexpected record: %+v", rec)
	}
}

func TestPodInfoAttrs(t *testing.T) {
	t.Setenv("POD_NAME", "test-pod-1")
	t.Setenv("POD_NAMESPACE", "default")

	var buf bytes.Buffer
	l := log.New(log.Options{Format: log.FormatJSON, Output: &buf})
	l.Info("test")

	var rec map[string]any
	if err := json.Unmarshal(buf.Bytes(), &rec); err != nil {
		t.Fatalf("not JSON: %v", err)
	}
	if rec["k8s.pod.name"] != "test-pod-1" {
		t.Errorf("missing pod.name attr: %+v", rec)
	}
	if rec["k8s.namespace"] != "default" {
		t.Errorf("missing namespace attr: %+v", rec)
	}
}

func TestLevelFromString_unknown(t *testing.T) {
	t.Parallel()
	got, ok := log.LevelFromString("trace")
	if ok {
		t.Error("expected ok=false for unknown level")
	}
	if got != slog.LevelInfo {
		t.Errorf("expected LevelInfo fallback, got %v", got)
	}
}

func TestNewTintFormat(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	l := log.New(log.Options{Format: log.FormatTint, Output: &buf})
	l.Info("hello tint")
	if buf.Len() == 0 {
		t.Error("tint format produced no output")
	}
}

func TestNewTypedNilOutputUsesDefault(t *testing.T) {
	t.Parallel()
	var output *bytes.Buffer
	logger := log.New(log.Options{Format: log.FormatJSON, Output: output})
	logger.Info("typed nil output")
}

func TestLevelFromString(t *testing.T) {
	t.Parallel()
	cases := map[string]slog.Level{
		"debug":   slog.LevelDebug,
		"INFO":    slog.LevelInfo,
		"warn":    slog.LevelWarn,
		"WARNING": slog.LevelWarn,
		"error":   slog.LevelError,
		"":        slog.LevelInfo,
	}
	for in, want := range cases {
		if got, _ := log.LevelFromString(in); got != want {
			t.Errorf("LevelFromString(%q) = %v, want %v", in, got, want)
		}
	}
}
