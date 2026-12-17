// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

// Package config is golusoris's config layer: a thin koanf v2 wrapper that
// loads from env + optional YAML/JSON files, with file-watch enabled by
// default so a mounted k8s ConfigMap update triggers reload callbacks
// without a pod restart.
//
// SIGHUP also triggers a re-read.
//
// Precedence, lowest to highest: Files (in order), SecretDirs (in order),
// environment variables, and *_FILE environment indirection. Setting both
// APP_X and APP_X_FILE fails. When [Options.DisableEnv] is true, the
// environment variable layer and *_FILE indirection are skipped. A reload
// re-applies the higher layers so a changed file never overrides a secret or
// the environment.
//
// [Options.ReadFile] lets a caller hand in the bytes of each Files entry, so a
// file it verified is not read a second time.
//
// Apps add structured config by calling [Config.Unmarshal] into their own
// struct.
package config

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"

	"github.com/go-viper/mapstructure/v2"
	"github.com/knadh/koanf/parsers/json"
	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/env/v2"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/v2"
	"go.uber.org/fx"
)

// Options configures the loader. Zero value is usable: env-only, prefix
// "APP_", delimiter ".".
type Options struct {
	// EnvPrefix filters env vars (e.g. "APP_" matches APP_DB_HOST). Stripped
	// before being keyed into koanf.
	EnvPrefix string
	// Delimiter is the koanf path separator. Default ".".
	Delimiter string
	// Files is a list of file paths to load (YAML or JSON, by extension).
	// Missing files are skipped silently unless named in RequiredFiles. The
	// first existing file wins on overlapping keys; later files override
	// earlier ones.
	Files []string
	// Watch enables file-watch on Files. Default true. Disable in tests.
	Watch bool
	// CompoundKeys opts specific leaf keys out of the env->koanf underscore
	// split. Each entry is the desired koanf path (e.g. "search.api_key" or
	// "auth.oidc.issuer_url"). This controls the stored tree and getters;
	// Unmarshal also resolves underscore paths from destination struct tags
	// automatically. Explicit entries take precedence over inferred paths.
	CompoundKeys []string
	// Logger receives file-watch and SIGHUP reload failures. Nil means
	// slog.Default(), which the log module rewires to the app handler.
	Logger *slog.Logger
	// SecretDirs lists mounted secret directories (Kubernetes secret
	// volumes). Each regular file is one key: the file name is the koanf
	// path (project a Secret key to "db.dsn" via the volume's items[].path),
	// the whitespace-trimmed content its value. Dot-prefixed entries and
	// subdirectories are skipped, missing dirs ignored, later dirs win.
	SecretDirs []string
	// FileEnvSuffix enables *_FILE indirection (e.g. "_FILE"):
	// APP_DB_DSN_FILE=/run/secrets/dsn sets db.dsn to the file content.
	// Empty disables it. Requires EnvPrefix. A CompoundKeys entry whose env
	// name ends in the suffix stays a plain path value.
	FileEnvSuffix string
	// MaxSecretBytes caps each secret file read from SecretDirs or *_FILE;
	// zero means DefaultMaxSecretBytes.
	MaxSecretBytes int64
	// DisableEnv skips loading from environment variables and skips
	// *_FILE indirection. When true, only Files and SecretDirs populate the
	// configuration.
	DisableEnv bool
	// ReadFile, when set, supplies the bytes of every Files entry: New, the
	// file-watch reload and the SIGHUP reload call it once per file load and
	// the package never opens or stats the path to load it. An error matching
	// fs.ErrNotExist marks the file missing (skipped unless required); any
	// other error fails New (wrapped) or, on reload, is logged and the old
	// values stay. The hook applies to Files only, not to SecretDirs or *_FILE
	// secrets. It may be called from the watcher goroutine, so a hook that can
	// block must bound itself. Nil reads Files from disk.
	ReadFile func(path string) ([]byte, error)
	// RequiredFiles lists Files entries (compared after filepath.Clean) that
	// must exist; an entry not in Files is a validation error. A missing
	// required file fails New with an error matching fs.ErrNotExist, fails
	// the watch start (the watch registration stats the path) and, on reload,
	// is logged with the old values kept.
	RequiredFiles []string
}

func (o Options) maxSecretBytes() int64 {
	if o.MaxSecretBytes == 0 {
		return DefaultMaxSecretBytes
	}
	return o.MaxSecretBytes
}

// validate rejects inconsistent Options: a negative MaxSecretBytes, a
// FileEnvSuffix without EnvPrefix, or a RequiredFiles entry not in Files.
func (o Options) validate() error {
	if o.MaxSecretBytes < 0 {
		return errors.New("config: MaxSecretBytes must not be negative")
	}
	if o.FileEnvSuffix != "" && o.EnvPrefix == "" {
		return errors.New("config: FileEnvSuffix requires EnvPrefix")
	}
	for _, req := range o.RequiredFiles {
		if !containsPath(o.Files, req) {
			return fmt.Errorf("config: RequiredFiles entry %q is not in Files", req)
		}
	}
	return nil
}

// containsPath reports whether paths holds path, both after filepath.Clean.
func containsPath(paths []string, path string) bool {
	clean := filepath.Clean(path)
	return slices.ContainsFunc(paths, func(p string) bool { return filepath.Clean(p) == clean })
}

// Config is the dependency apps inject.
type Config struct {
	k    *koanf.Koanf
	opts Options

	mu        sync.RWMutex
	listeners []func()
	envValues map[string]string
}

// Get returns the value for path or "" if absent.
func (c *Config) Get(path string) string { return c.k.String(path) }

// Bool returns the bool at path (false if absent or not parseable).
func (c *Config) Bool(path string) bool { return c.k.Bool(path) }

// Int returns the int at path (0 if absent or not parseable).
func (c *Config) Int(path string) int { return c.k.Int(path) }

// Int64 returns the int64 at path (0 if absent or not parseable).
func (c *Config) Int64(path string) int64 { return c.k.Int64(path) }

// Float returns the float64 at path (0 if absent or not parseable).
func (c *Config) Float(path string) float64 { return c.k.Float64(path) }

// String returns the string at path ("" if absent).
func (c *Config) String(path string) string { return c.k.String(path) }

// Strings returns the []string at path (nil if absent).
func (c *Config) Strings(p string) []string { return c.k.Strings(p) }

// Exists reports whether path is set.
func (c *Config) Exists(path string) bool { return c.k.Exists(path) }

// All returns a flat map of all configured keys.
func (c *Config) All() map[string]any { return c.k.All() }

// Unmarshal decodes a key (or "" for root) into a struct. String values like
// "5s" decode into [time.Duration]; comma-separated strings decode into
// []string. Struct tags use the `koanf` key (e.g. `koanf:"dsn"`). With a
// nonempty EnvPrefix and env enabled, underscore paths inferred from a pointer
// to a struct receive env overrides captured at load/reload, after the main
// decode. Traversal is bounded to 32 struct levels and 4096 fields; exceeding
// either limit returns an error. Unmatched fields retain decoded/default values.
// Automatic underscore mapping does not resolve FileEnvSuffix indirection.
func (c *Config) Unmarshal(path string, into any) error {
	c.mu.RLock()
	defer c.mu.RUnlock()
	conf := koanf.UnmarshalConf{
		Tag: "koanf",
		DecoderConfig: &mapstructure.DecoderConfig{
			Result:           into,
			WeaklyTypedInput: true,
			DecodeHook: mapstructure.ComposeDecodeHookFunc(
				mapstructure.StringToTimeDurationHookFunc(),
				mapstructure.StringToSliceHookFunc(","),
			),
		},
	}
	if err := c.k.UnmarshalWithConf(path, into, conf); err != nil {
		return fmt.Errorf("config: unmarshal %q: %w", path, err)
	}
	return c.unmarshalEnv(path, into, conf)
}

// OnChange registers a callback fired whenever a watched config file changes
// or SIGHUP is received. Callbacks run synchronously in the watcher goroutine
// — keep them quick or fan out to a worker.
func (c *Config) OnChange(fn func()) {
	if fn == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.listeners = append(c.listeners, fn)
}

func (c *Config) fire() {
	c.mu.RLock()
	ls := append([]func(){}, c.listeners...)
	c.mu.RUnlock()
	for _, fn := range ls {
		fn()
	}
}

// envTransform builds the env.Provider TransformFunc. The default strips the
// prefix, lowercases, and replaces every underscore with the delimiter
// (APP_DB_HOST -> db.host). When opts.CompoundKeys is set, env vars matching a
// declared compound key keep that key's underscores in its leaf segment.
func envTransform(opts Options) func(string, string) (string, any) {
	lookup := compoundLookup(opts)
	return func(k, v string) (string, any) {
		stripped := strings.TrimPrefix(k, opts.EnvPrefix)
		if _, compound := lookup[stripped]; !compound && opts.FileEnvSuffix != "" &&
			strings.HasSuffix(stripped, opts.FileEnvSuffix) {
			return "", nil // *_FILE indirection is applied by loadFileEnv
		}
		return envKey(stripped, opts, lookup), v
	}
}

// envKey maps a prefix-stripped env name to its koanf path: a declared
// compound key, else lowercased with every underscore split.
func envKey(stripped string, opts Options, lookup map[string]string) string {
	if key, ok := lookup[stripped]; ok {
		return key
	}
	return strings.ReplaceAll(strings.ToLower(stripped), "_", opts.Delimiter)
}

// compoundLookup maps the prefix-stripped, uppercased env-name form of each
// declared compound key to its desired koanf path. For "search.api_key" it
// maps "SEARCH_API_KEY" -> "search.api_key". Returns nil when none declared so
// the default path stays allocation-free.
func compoundLookup(opts Options) map[string]string {
	if len(opts.CompoundKeys) == 0 {
		return nil
	}
	lookup := make(map[string]string, len(opts.CompoundKeys))
	for _, key := range opts.CompoundKeys {
		envName := strings.ToUpper(strings.ReplaceAll(key, opts.Delimiter, "_"))
		lookup[envName] = key
	}
	return lookup
}

// New loads the configuration with the given options.
func New(opts Options) (*Config, error) {
	if opts.Delimiter == "" {
		opts.Delimiter = "."
	}
	if err := opts.validate(); err != nil {
		return nil, err
	}

	k := koanf.New(opts.Delimiter)

	// Files first (later override earlier).
	for _, path := range opts.Files {
		if _, err := loadFile(k, opts, path); err != nil {
			return nil, err
		}
	}

	c := &Config{k: k, opts: opts}
	if err := c.overlay(); err != nil {
		return nil, err
	}
	return c, nil
}

// overlay applies the layers above Files: secret dirs, env (APP_DB_HOST ->
// db.host), then *_FILE indirection.
func (c *Config) overlay() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := loadSecretDirs(c.k, c.opts); err != nil {
		return err
	}
	if c.opts.DisableEnv {
		c.envValues = nil
		return nil
	}
	values := make(map[string]string)
	transform := envTransform(c.opts)
	envProvider := env.Provider(c.opts.Delimiter, env.Opt{
		Prefix: c.opts.EnvPrefix,
		TransformFunc: func(name, value string) (string, any) {
			key, result := transform(name, value)
			if key != "" && c.opts.EnvPrefix != "" {
				values[strings.TrimPrefix(name, c.opts.EnvPrefix)] = value
			}
			return key, result
		},
	})
	if err := c.k.Load(envProvider, nil); err != nil {
		return fmt.Errorf("config: load env: %w", err)
	}
	if err := loadFileEnv(c.k, c.opts); err != nil {
		return err
	}
	c.envValues = values
	return nil
}

// logger returns the reload-failure logger, defaulting to slog.Default().
func (c *Config) logger() *slog.Logger {
	if c.opts.Logger != nil {
		return c.opts.Logger
	}
	return slog.Default()
}

// bytesProvider adapts bytes already in memory to a koanf.Provider.
type bytesProvider []byte

// ReadBytes returns the held bytes.
func (b bytesProvider) ReadBytes() ([]byte, error) { return b, nil }

// Read is unsupported: the bytes need a parser.
func (bytesProvider) Read() (map[string]any, error) {
	return nil, errors.New("config: bytes provider does not support Read")
}

// fileSource resolves one Files entry to a provider. Without opts.ReadFile it
// stats the path and returns the file provider; with it, it calls the hook
// once. absent is non-nil when the file is missing (stat error, or hook error
// matching fs.ErrNotExist); err reports a hook failure that is not absence.
func fileSource(opts Options, path string) (prov koanf.Provider, absent, err error) {
	if opts.ReadFile == nil {
		if _, serr := os.Stat(path); serr != nil {
			return nil, serr, nil
		}
		return file.Provider(path), nil, nil
	}
	b, rerr := opts.ReadFile(path)
	if rerr != nil {
		if errors.Is(rerr, fs.ErrNotExist) {
			return nil, rerr, nil
		}
		return nil, nil, fmt.Errorf("config: read %s: %w", path, rerr)
	}
	return bytesProvider(b), nil, nil
}

// loadFile reads and parses one Files entry into k; New, the watch reload and
// the SIGHUP reload all use it. absent carries the cause when an optional file
// is missing and nothing was loaded; a missing required file is an err.
func loadFile(k *koanf.Koanf, opts Options, path string) (absent, err error) {
	prov, absent, err := fileSource(opts, path)
	if err != nil {
		return nil, err
	}
	if absent != nil {
		if containsPath(opts.RequiredFiles, path) {
			return nil, fmt.Errorf("config: required file %s: %w", path, absent)
		}
		return absent, nil
	}
	p := parserFor(path)
	if p == nil {
		return nil, fmt.Errorf("config: unsupported file extension %q", path)
	}
	if err = k.Load(prov, p); err != nil {
		return nil, fmt.Errorf("config: load %s: %w", path, err)
	}
	return nil, nil
}

// reload re-reads one watched file; a file gone since its event is a logged
// failure.
func (c *Config) reload(path string) {
	if absent := c.reloadFile(path); absent != nil {
		c.logger().Warn("config: reload failed", slog.String("path", path), slog.Any("err", absent))
	}
}

// reloadFile re-reads one file into the tree and logs (never drops) a failure.
// It returns the cause when an optional file is missing.
func (c *Config) reloadFile(path string) error {
	absent, err := loadFile(c.k, c.opts, path)
	if err != nil {
		c.logger().Warn("config: reload failed", slog.String("path", path), slog.Any("err", err))
		return nil
	}
	if absent != nil {
		return absent
	}
	// Re-apply higher layers so the reloaded file never wins over them.
	if err := c.overlay(); err != nil {
		c.logger().Warn("config: reapply secrets and env failed", slog.String("path", path), slog.Any("err", err))
	}
	return nil
}

// startWatch wires file watchers + SIGHUP handler. Returns a stop func; on a
// watch registration failure, or a missing required file, the
// already-registered watches are torn down. The registration stats the path;
// it never opens it.
func (c *Config) startWatch(ctx context.Context) (func(), error) {
	stops := make([]func(), 0, len(c.opts.Files)+1)
	stopAll := func() {
		for _, s := range stops {
			s()
		}
	}

	if c.opts.Watch {
		for _, path := range c.opts.Files {
			if _, err := os.Stat(path); err != nil {
				if containsPath(c.opts.RequiredFiles, path) {
					stopAll()
					return nil, fmt.Errorf("config: required file %s: %w", path, err)
				}
				continue
			}
			stop, err := c.watchFile(path)
			if err != nil {
				stopAll()
				return nil, err
			}
			stops = append(stops, stop)
		}
	}

	stops = append(stops, c.startHUP(ctx))
	return stopAll, nil
}

// watchFile registers a change watcher on path and returns its unwatch func.
func (c *Config) watchFile(path string) (func(), error) {
	fp := file.Provider(path)
	err := fp.Watch(func(_ any, err error) {
		if err != nil {
			c.logger().Warn("config: watch event failed", slog.String("path", path), slog.Any("err", err))
			return
		}
		c.reload(path)
		c.fire()
	})
	if err != nil {
		return nil, fmt.Errorf("config: watch %s: %w", path, err)
	}
	return func() {
		if uerr := fp.Unwatch(); uerr != nil {
			c.logger().Debug("config: unwatch failed", slog.String("path", path), slog.Any("err", uerr))
		}
	}, nil
}

// startHUP reloads all files + fires listeners on SIGHUP until stopped.
func (c *Config) startHUP(ctx context.Context) func() {
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGHUP)
	hupCtx, cancel := context.WithCancel(ctx)
	go func() {
		for hupCtx.Err() == nil {
			select {
			case <-hupCtx.Done():
				return
			case <-sigs:
				c.reloadAll()
				c.fire()
			}
		}
	}()
	return func() { signal.Stop(sigs); cancel() }
}

// reloadAll re-reads every Files entry for the SIGHUP handler. A missing
// optional file is skipped, as in New.
func (c *Config) reloadAll() {
	for _, path := range c.opts.Files {
		if absent := c.reloadFile(path); absent != nil {
			c.logger().Debug("config: reload skipped missing file", slog.String("path", path), slog.Any("err", absent))
		}
	}
}

// parserFor returns the parser for path's extension, nil when unsupported.
func parserFor(path string) koanf.Parser {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".yaml", ".yml":
		return yaml.Parser()
	case ".json":
		return json.Parser()
	}
	return nil
}

// Module provides a [*Config] built from default Options (env-prefix "APP_",
// no files). Apps can override by supplying their own [Options] before this
// module via fx.Replace or fx.Decorate.
var Module = fx.Module(
	"golusoris.config",
	fx.Provide(func() Options {
		return Options{
			EnvPrefix: "APP_",
			Delimiter: ".",
			Watch:     true,
		}
	}),
	fx.Provide(func(opts Options, lc fx.Lifecycle) (*Config, error) {
		c, err := New(opts)
		if err != nil {
			return nil, err
		}
		var stop func()
		lc.Append(fx.Hook{
			OnStart: func(ctx context.Context) (err error) {
				stop, err = c.startWatch(ctx)
				return err
			},
			OnStop: func(_ context.Context) error {
				if stop != nil {
					stop()
				}
				return nil
			},
		})
		return c, nil
	}),
)
