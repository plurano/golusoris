// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

// Package scaffold runs bounded helper programs with repository-local Git variables stripped.
package scaffold

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	defaultTimeout         = 5 * time.Minute
	defaultOutputLimit     = 64 << 10
	commandWaitDelay       = time.Second
	commandOutputTruncated = "\n...[output truncated]"
)

// errStdoutTruncated marks RunStdout output cut at OutputLimit.
var errStdoutTruncated = errors.New("stdout exceeded its output limit")

// Command describes one bounded helper program invocation.
type Command struct {
	Name        string
	Args        []string
	Dir         string
	Timeout     time.Duration
	OutputLimit int
}

// Runner executes bounded helper commands without repository-local Git variables.
type Runner struct {
	localEnvVars []string
	env          []string
}

type boundedCommandOutput struct {
	mu        sync.Mutex
	bytes     []byte
	limit     int
	truncated bool
	cutOff    bool
}

// NewRunner queries Git for repository-local environment variables once and builds a sanitized child environment.
func NewRunner(ctx context.Context) (*Runner, error) {
	// Separate stderr keeps warnings and GIT_TRACE lines out of the variable list.
	diagnostics := &boundedCommandOutput{limit: defaultOutputLimit}
	out, truncated, err := runBounded(
		ctx,
		Command{Name: "git", Args: []string{"rev-parse", "--local-env-vars"}},
		defaultTimeout,
		defaultOutputLimit,
		nil,
		diagnostics,
	)
	if err != nil {
		if text := strings.TrimSpace(diagnostics.String()); text != "" {
			return nil, fmt.Errorf("scaffold: git rev-parse --local-env-vars: %w\n%s", err, text)
		}
		return nil, fmt.Errorf("scaffold: git rev-parse --local-env-vars: %w", err)
	}
	if truncated {
		return nil, errors.New("scaffold: git rev-parse --local-env-vars output truncated")
	}
	names, err := parseLocalEnvVars(out)
	if err != nil {
		return nil, err
	}
	return &Runner{
		localEnvVars: names,
		env:          filterEnv(os.Environ(), names, runtime.GOOS == "windows"),
	}, nil
}

// Run executes cmd under the sanitized environment, enforcing timeout and combined-output bounds.
// Timeout or cancellation kills only the direct child. Descendants can outlive Run.
// If a descendant holds output open past WaitDelay after the child exits, Run returns incomplete output and wraps exec.ErrWaitDelay, next to *exec.ExitError for a nonzero exit.
// A descendant that closed or redirected its output is not seen.
func (r *Runner) Run(ctx context.Context, cmd Command) (string, error) {
	out, _, err := r.run(ctx, cmd, nil)
	return out, err
}

// RunStdout is Run with stdout and stderr returned apart, for output a parser reads.
// OutputLimit bounds stdout, and stdout over that bound is an error; stderr keeps the default bound and its truncation marker.
func (r *Runner) RunStdout(ctx context.Context, cmd Command) (stdout, stderr string, err error) {
	diagnostics := &boundedCommandOutput{limit: defaultOutputLimit}
	out, truncated, err := r.run(ctx, cmd, diagnostics)
	if err == nil && truncated {
		return "", diagnostics.String(), fmt.Errorf("scaffold: run %s: %w", cmd.Name, errStdoutTruncated)
	}
	return out, diagnostics.String(), err
}

// run validates cmd and executes it under the sanitized environment; a nil stderr joins both streams.
func (r *Runner) run(ctx context.Context, cmd Command, stderr *boundedCommandOutput) (string, bool, error) {
	if r == nil || len(r.localEnvVars) == 0 || r.env == nil {
		return "", false, errors.New("scaffold: runner is not initialized")
	}
	if cmd.Name == "" {
		return "", false, errors.New("scaffold: command name is empty")
	}
	timeout, outputLimit, err := resolveLimits(cmd.Timeout, cmd.OutputLimit)
	if err != nil {
		return "", false, err
	}
	out, truncated, runErr := runBounded(ctx, cmd, timeout, outputLimit, r.env, stderr)
	if runErr != nil {
		return out, truncated, fmt.Errorf("scaffold: run %s: %w", cmd.Name, runErr)
	}
	return out, truncated, nil
}

// resolveLimits applies package defaults to zero bounds and rejects negative values.
func resolveLimits(timeout time.Duration, outputLimit int) (time.Duration, int, error) {
	if timeout < 0 {
		return 0, 0, fmt.Errorf("scaffold: negative timeout %s", timeout)
	}
	if outputLimit < 0 {
		return 0, 0, fmt.Errorf("scaffold: negative output limit %d", outputLimit)
	}
	if timeout == 0 {
		timeout = defaultTimeout
	}
	if outputLimit == 0 {
		outputLimit = defaultOutputLimit
	}
	return timeout, outputLimit, nil
}

// parseLocalEnvVars validates the newline-separated variable list emitted by git rev-parse --local-env-vars.
func parseLocalEnvVars(out string) ([]string, error) {
	trimmed := strings.TrimSuffix(out, "\n")
	trimmed = strings.TrimSuffix(trimmed, "\r")
	if trimmed == "" {
		return nil, errors.New("scaffold: git rev-parse --local-env-vars returned empty list")
	}
	lines := strings.Split(trimmed, "\n")
	names := make([]string, 0, len(lines))
	for _, raw := range lines {
		name := strings.TrimSuffix(raw, "\r")
		if !isEnvName(name) {
			return nil, fmt.Errorf("scaffold: invalid environment variable name %q", name)
		}
		names = append(names, name)
	}
	return names, nil
}

// isEnvName reports whether name is a portable POSIX environment identifier.
func isEnvName(name string) bool {
	if name == "" || !isEnvStart(name[0]) {
		return false
	}
	for i := 1; i < len(name); i++ {
		c := name[i]
		if !isEnvStart(c) && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}

// isEnvStart reports whether c may begin a POSIX environment variable name.
func isEnvStart(c byte) bool {
	return c == '_' || ('A' <= c && c <= 'Z') || ('a' <= c && c <= 'z')
}

// filterEnv returns a non-nil copy of environ with every blocked variable name removed.
func filterEnv(environ, blocked []string, foldCase bool) []string {
	drop := make(map[string]struct{}, len(blocked))
	for _, name := range blocked {
		drop[normalizeEnvName(name, foldCase)] = struct{}{}
	}
	kept := make([]string, 0, len(environ))
	for _, entry := range environ {
		key, _, ok := strings.Cut(entry, "=")
		if !ok {
			key = entry
		}
		if _, blockedKey := drop[normalizeEnvName(key, foldCase)]; blockedKey {
			continue
		}
		kept = append(kept, entry)
	}
	return kept
}

// normalizeEnvName folds variable-name case only when comparing with Windows semantics.
func normalizeEnvName(name string, foldCase bool) string {
	if foldCase {
		return strings.ToUpper(name)
	}
	return name
}

// runBounded runs cmd with bounded output, 1s wait delay, and caller-winning context cancellation.
// A nil stderr joins both streams in the returned output.
func runBounded(
	ctx context.Context,
	cmd Command,
	timeout time.Duration,
	outputLimit int,
	env []string,
	stderr *boundedCommandOutput,
) (string, bool, error) {
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	output := &boundedCommandOutput{limit: outputLimit}
	command := exec.CommandContext(runCtx, cmd.Name, cmd.Args...) // #nosec G204 -- callers pass fixed helper executables
	command.Dir = cmd.Dir
	if env != nil {
		command.Env = slices.Clone(env)
		if cmd.Dir != "" {
			// os/exec sets PWD for Dir only when Env is nil; the parent's PWD would be wrong here.
			dir, err := filepath.Abs(cmd.Dir)
			if err != nil {
				return "", false, fmt.Errorf("resolve directory: %w", err)
			}
			command.Env = append(command.Env, "PWD="+dir)
		}
	}
	command.Stdout = output
	command.Stderr = output
	if stderr != nil {
		command.Stderr = stderr
	}
	command.WaitDelay = commandWaitDelay
	err := command.Run()
	if ctxErr := runCtx.Err(); ctxErr != nil {
		return output.String(), output.isTruncated(), ctxErr
	}
	return output.String(), output.isTruncated(), joinWaitDelay(err, output, stderr)
}

// joinWaitDelay adds exec.ErrWaitDelay to a nonzero exit whose output was cut off, because os/exec reports only the exit.
func joinWaitDelay(err error, outputs ...*boundedCommandOutput) error {
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || !slices.ContainsFunc(outputs, (*boundedCommandOutput).isCutOff) {
		return err
	}
	return fmt.Errorf("%w: %w", err, exec.ErrWaitDelay)
}

// ReadFrom copies r through Write and marks the output as cut off when r fails before its end.
func (o *boundedCommandOutput) ReadFrom(r io.Reader) (int64, error) {
	// The wrapper hides ReadFrom, so io.Copy cannot call back into it.
	n, err := io.Copy(struct{ io.Writer }{o}, r)
	if err != nil {
		o.mu.Lock()
		defer o.mu.Unlock()
		o.cutOff = true
		return n, fmt.Errorf("read command output: %w", err)
	}
	return n, nil
}

// Write appends up to the remaining byte budget and marks any overflow as truncated.
func (o *boundedCommandOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	written := len(p)
	remaining := max(o.limit-len(o.bytes), 0)
	if len(p) > remaining {
		o.truncated = true
		p = p[:remaining]
	}
	o.bytes = append(o.bytes, p...)
	return written, nil
}

// String renders the captured output, replacing the tail with the truncation marker when capped.
func (o *boundedCommandOutput) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.truncated || o.limit <= 0 {
		return string(o.bytes)
	}
	markerLength := min(len(commandOutputTruncated), o.limit)
	prefixLength := min(o.limit-markerLength, len(o.bytes))
	return string(o.bytes[:prefixLength]) + commandOutputTruncated[:markerLength]
}

// isTruncated reports whether output exceeded the configured byte limit.
func (o *boundedCommandOutput) isTruncated() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.truncated
}

// isCutOff reports whether reading stopped before the command's output ended; a nil output was never read.
func (o *boundedCommandOutput) isCutOff() bool {
	if o == nil {
		return false
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.cutOff
}
