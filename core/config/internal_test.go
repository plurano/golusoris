// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package config

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParserFor_yaml(t *testing.T) {
	t.Parallel()
	if parserFor("config.yaml") == nil {
		t.Error("expected non-nil parser for .yaml")
	}
	if parserFor("config.yml") == nil {
		t.Error("expected non-nil parser for .yml")
	}
}

func TestParserFor_json(t *testing.T) {
	t.Parallel()
	if parserFor("config.json") == nil {
		t.Error("expected non-nil parser for .json")
	}
}

func TestParserFor_unknown(t *testing.T) {
	t.Parallel()
	if parserFor("config.toml") != nil {
		t.Error("expected nil parser for .toml")
	}
}

func TestCompoundLookup(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		opts Options
		want map[string]string
	}{
		{
			name: "none declared returns nil",
			opts: Options{Delimiter: "."},
			want: nil,
		},
		{
			name: "single leaf compound",
			opts: Options{Delimiter: ".", CompoundKeys: []string{"search.api_key"}},
			want: map[string]string{"SEARCH_API_KEY": "search.api_key"},
		},
		{
			name: "nested compound",
			opts: Options{Delimiter: ".", CompoundKeys: []string{"auth.oidc.issuer_url"}},
			want: map[string]string{"AUTH_OIDC_ISSUER_URL": "auth.oidc.issuer_url"},
		},
		{
			name: "custom delimiter",
			opts: Options{Delimiter: "/", CompoundKeys: []string{"search/api_key"}},
			want: map[string]string{"SEARCH_API_KEY": "search/api_key"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := compoundLookup(tt.opts)
			if len(got) != len(tt.want) {
				t.Fatalf("compoundLookup() = %v, want %v", got, tt.want)
			}
			for k, v := range tt.want {
				if got[k] != v {
					t.Errorf("compoundLookup()[%q] = %q, want %q", k, got[k], v)
				}
			}
		})
	}
}

func TestEnvTransform(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		opts    Options
		envKey  string
		wantKey string
	}{
		{
			name:    "default splits every underscore",
			opts:    Options{EnvPrefix: "APP_", Delimiter: "."},
			envKey:  "APP_SEARCH_API_KEY",
			wantKey: "search.api.key",
		},
		{
			name:    "declared compound preserves leaf underscore",
			opts:    Options{EnvPrefix: "APP_", Delimiter: ".", CompoundKeys: []string{"search.api_key"}},
			envKey:  "APP_SEARCH_API_KEY",
			wantKey: "search.api_key",
		},
		{
			name:    "non-declared var still splits when compounds present",
			opts:    Options{EnvPrefix: "APP_", Delimiter: ".", CompoundKeys: []string{"search.api_key"}},
			envKey:  "APP_DB_HOST",
			wantKey: "db.host",
		},
		{
			name:    "nested compound preserves only leaf underscore",
			opts:    Options{EnvPrefix: "APP_", Delimiter: ".", CompoundKeys: []string{"auth.oidc.issuer_url"}},
			envKey:  "APP_AUTH_OIDC_ISSUER_URL",
			wantKey: "auth.oidc.issuer_url",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fn := envTransform(tt.opts)
			gotKey, gotVal := fn(tt.envKey, "v")
			if gotKey != tt.wantKey {
				t.Errorf("envTransform key = %q, want %q", gotKey, tt.wantKey)
			}
			if gotVal != "v" {
				t.Errorf("envTransform value = %v, want \"v\"", gotVal)
			}
		})
	}
}

func TestFire_invokesListeners(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "c.yaml")
	if err := os.WriteFile(path, []byte("x: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := New(Options{Files: []string{path}})
	if err != nil {
		t.Fatal(err)
	}
	var called int
	c.OnChange(func() { called++ })
	c.OnChange(nil)
	c.fire()
	c.fire()
	if called != 2 {
		t.Errorf("fire called listeners %d times, want 2", called)
	}
}

func TestLogger_DefaultsToSlogDefault(t *testing.T) {
	t.Parallel()
	c := &Config{opts: Options{}}
	if c.logger() != slog.Default() {
		t.Error("logger() with a nil Options.Logger should return slog.Default()")
	}
	custom := slog.New(slog.DiscardHandler)
	c = &Config{opts: Options{Logger: custom}}
	if c.logger() != custom {
		t.Error("logger() should return the configured Options.Logger")
	}
}

// TestReload_LogsFailureThroughOptionsLogger pins the HISS-07 contract for the
// file-watch / SIGHUP reload path: a good reload updates the tree silently, a
// bad one is logged through Options.Logger and leaves the last good tree.
func TestReload_LogsFailureThroughOptionsLogger(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "cfg.yaml")
	if err := os.WriteFile(path, []byte("x: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	c, err := New(Options{
		Files:  []string{path},
		Logger: slog.New(slog.NewTextHandler(&buf, nil)),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	// positive: a valid rewrite is merged and nothing is logged.
	if err := os.WriteFile(path, []byte("x: 2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c.reload(path)
	if got := c.k.Int("x"); got != 2 {
		t.Errorf("after valid reload x = %d, want 2", got)
	}
	if buf.Len() != 0 {
		t.Errorf("valid reload logged %q, want nothing", buf.String())
	}

	// negative: malformed YAML is reported, the last good tree survives.
	if err := os.WriteFile(path, []byte("x: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c.reload(path)
	if !strings.Contains(buf.String(), "config: reload failed") {
		t.Errorf("invalid reload logged %q, want a reload-failed record", buf.String())
	}
	if got := c.k.Int("x"); got != 2 {
		t.Errorf("after invalid reload x = %d, want last good value 2", got)
	}
}

// TestReloadKeepsSecretPrecedence proves a reloaded file never overrides a
// secret-dir value: reload re-applies the higher layers.
func TestReloadKeepsSecretPrecedence(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "cfg.yaml")
	if err := os.WriteFile(path, []byte("token: file\nlevel: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	secretDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(secretDir, "token"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := New(Options{EnvPrefix: "CFGRELOAD_UNSET_", Files: []string{path}, SecretDirs: []string{secretDir}})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err = os.WriteFile(path, []byte("token: file-again\nlevel: 2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c.reload(path)
	if got := c.k.String("token"); got != "secret" {
		t.Fatalf("token after reload = %q, want secret", got)
	}
	if got := c.k.Int("level"); got != 2 {
		t.Fatalf("level after reload = %d, want 2", got)
	}
}

func TestFileEnvKey(t *testing.T) {
	t.Parallel()
	opts := Options{EnvPrefix: "APP_", Delimiter: ".", FileEnvSuffix: "_FILE", CompoundKeys: []string{"db.read_dsn", "tls.cert_file"}}
	lookup := compoundLookup(opts)
	tests := []struct {
		name, key string
		ok        bool
	}{
		{"APP_DB_DSN_FILE", "db.dsn", true},
		{"APP_DB_READ_DSN_FILE", "db.read_dsn", true},
		{"APP_TLS_CERT_FILE", "", false},
		{"APP__FILE", "", false},
		{"APP_FILE", "", false},
		{"OTHER_DB_DSN_FILE", "", false},
		{"APP_DB_DSN", "", false},
	}
	for _, tt := range tests {
		key, _, ok := fileEnvKey(tt.name, opts, lookup)
		if ok != tt.ok || key != tt.key {
			t.Errorf("fileEnvKey(%q) = %q, %v; want %q, %v", tt.name, key, ok, tt.key, tt.ok)
		}
	}
}
