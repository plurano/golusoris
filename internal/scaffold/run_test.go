// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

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
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// helperBlockFor allows hosted Windows start-up latency while distinguishing deadline return from helper completion.
const helperBlockFor = time.Minute

// helperDeadline leaves the helper time to write its start marker before the deadline fires.
const helperDeadline = 10 * time.Second

// blockingOutput is what the blocking helper prints before it sleeps.
const blockingOutput = "blocking"

const (
	fakeGitModeEnv   = "GOLUSORIS_SCAFFOLD_FAKE_GIT_MODE"
	fakeGitLogEnv    = "GOLUSORIS_SCAFFOLD_FAKE_GIT_LOG"
	fakeGitMarkerEnv = "GOLUSORIS_SCAFFOLD_FAKE_GIT_MARKER"
)

// TestMain intercepts fake-git invocations before running the test suite.
func TestMain(m *testing.M) {
	if isFakeGitInvocation() {
		if mode, ok := os.LookupEnv(fakeGitModeEnv); ok {
			runFakeGit(mode)
		}
	}
	os.Exit(m.Run())
}

// TestRunTimesOutFromBackground verifies that a command exceeding Timeout fails with context.DeadlineExceeded.
func TestRunTimesOutFromBackground(t *testing.T) {
	t.Parallel()
	requireGitTool(t)
	runner, err := NewRunner(t.Context())
	require.NoError(t, err)
	marker, name, args := blockingHelper(t)
	started := time.Now()

	out, err := runner.Run(t.Context(), Command{
		Name:        name,
		Args:        args,
		Timeout:     helperDeadline,
		OutputLimit: 128,
	})

	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Equal(t, blockingOutput, out, "output written before the deadline must be returned")
	requireSingleScaffoldPrefix(t, err)
	require.Less(t, time.Since(started), helperBlockFor/2)
	require.FileExists(t, marker, "helper must start before the deadline")
}

// TestRunReturnsWhenGrandchildKeepsOutputOpen verifies a process left behind by the command cannot hold Run up.
func TestRunReturnsWhenGrandchildKeepsOutputOpen(t *testing.T) {
	t.Parallel()
	requireGitTool(t)
	runner, err := NewRunner(t.Context())
	require.NoError(t, err)
	for _, tt := range []struct {
		name     string
		held     string
		exitCode int
		split    bool
	}{
		{name: "success", held: "both"},
		{name: "failure, stdout held", held: "stdout", exitCode: 7},
		{name: "failure, stderr held", held: "stderr", exitCode: 7},
		{name: "failure, stdout held, streams apart", held: "stdout", exitCode: 7, split: true},
		{name: "failure, stderr held, streams apart", held: "stderr", exitCode: 7, split: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			pidFile := filepath.Join(t.TempDir(), "pid")
			name, args := helperCommand("orphan", 0, tt.exitCode)
			t.Cleanup(func() { killRecordedProcess(t, pidFile) })
			cmd := Command{Name: name, Args: append(args, pidFile, tt.held), OutputLimit: 128}
			started := time.Now()

			var runErr error
			if tt.split {
				_, _, runErr = runner.RunStdout(t.Context(), cmd)
			} else {
				_, runErr = runner.Run(t.Context(), cmd)
			}

			require.Less(t, time.Since(started), 15*time.Second)
			require.ErrorIs(t, runErr, exec.ErrWaitDelay)
			requireSingleScaffoldPrefix(t, runErr)
			var exitErr *exec.ExitError
			require.Equal(t, tt.exitCode != 0, errors.As(runErr, &exitErr))
			if exitErr != nil {
				require.Equal(t, tt.exitCode, exitErr.ExitCode())
			}
		})
	}
}

// TestRunPreservesEarlierCallerDeadline verifies that an earlier caller deadline overrides Command.Timeout.
func TestRunPreservesEarlierCallerDeadline(t *testing.T) {
	t.Parallel()
	requireGitTool(t)
	runner, err := NewRunner(t.Context())
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), helperDeadline)
	defer cancel()
	marker, name, args := blockingHelper(t)
	started := time.Now()

	_, err = runner.Run(ctx, Command{
		Name:        name,
		Args:        args,
		Timeout:     time.Minute,
		OutputLimit: 128,
	})

	require.ErrorIs(t, err, context.DeadlineExceeded)
	requireSingleScaffoldPrefix(t, err)
	require.Less(t, time.Since(started), helperBlockFor/2)
	require.FileExists(t, marker, "helper must start before the deadline")
}

// TestRunPreservesCallerCancellation verifies that a canceled caller context aborts execution with context.Canceled.
func TestRunPreservesCallerCancellation(t *testing.T) {
	t.Parallel()
	requireGitTool(t)
	runner, err := NewRunner(t.Context())
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	name, args := helperCommand("block", 0, 0)

	_, err = runner.Run(ctx, Command{
		Name:        name,
		Args:        args,
		Timeout:     time.Minute,
		OutputLimit: 128,
	})

	require.ErrorIs(t, err, context.Canceled)
	requireSingleScaffoldPrefix(t, err)
}

// TestRunCapsOutputAtBoundary verifies truncation markers appear one byte past OutputLimit and preserve ExitError.
func TestRunCapsOutputAtBoundary(t *testing.T) {
	t.Parallel()
	requireGitTool(t)
	runner, err := NewRunner(t.Context())
	require.NoError(t, err)
	const outputLimit = 128
	for _, tt := range []struct {
		name          string
		outputBytes   int
		exitCode      int
		wantTruncated bool
	}{
		{name: "exact limit on failure", outputBytes: outputLimit, exitCode: 7},
		{name: "one byte over on failure", outputBytes: outputLimit + 1, exitCode: 7, wantTruncated: true},
		{name: "exact limit on success", outputBytes: outputLimit, exitCode: 0},
		{name: "one byte over on success", outputBytes: outputLimit + 1, exitCode: 0, wantTruncated: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			name, args := helperCommand("output", tt.outputBytes, tt.exitCode)

			out, runErr := runner.Run(t.Context(), Command{
				Name:        name,
				Args:        args,
				Timeout:     helperBlockFor,
				OutputLimit: outputLimit,
			})

			require.Len(t, out, outputLimit)
			require.Equal(t, tt.wantTruncated, strings.HasSuffix(out, commandOutputTruncated))
			if tt.exitCode == 0 {
				require.NoError(t, runErr)
				return
			}
			require.Error(t, runErr)
			require.NotErrorIs(t, runErr, context.DeadlineExceeded)
			require.NotErrorIs(t, runErr, exec.ErrWaitDelay)
			require.EqualError(t, runErr, fmt.Sprintf("scaffold: run %s: exit status %d", name, tt.exitCode))
			requireSingleScaffoldPrefix(t, runErr)
			var exitErr *exec.ExitError
			require.ErrorAs(t, runErr, &exitErr)
			require.ErrorIs(t, runErr, exitErr)
			require.Equal(t, tt.exitCode, exitErr.ExitCode())
		})
	}
}

// TestRunStdoutSeparatesStreams verifies parsed output never mixes with stderr and is refused once cut.
func TestRunStdoutSeparatesStreams(t *testing.T) {
	t.Parallel()
	requireGitTool(t)
	runner, err := NewRunner(t.Context())
	require.NoError(t, err)
	const outputLimit = 128
	for _, tt := range []struct {
		name        string
		outputBytes int
		exitCode    int
		wantStdout  string
		wantErr     string
	}{
		{name: "at limit", outputBytes: 2 * outputLimit, wantStdout: strings.Repeat("o", outputLimit)},
		{name: "over limit", outputBytes: 2*outputLimit + 2, wantErr: "stdout exceeded its output limit"},
		{name: "command failure", outputBytes: 4, exitCode: 7, wantStdout: "oo", wantErr: "exit status 7"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			name, args := helperCommand("output", tt.outputBytes, tt.exitCode)

			stdout, stderr, runErr := runner.RunStdout(t.Context(), Command{Name: name, Args: args, OutputLimit: outputLimit})

			require.Equal(t, tt.wantStdout, stdout)
			require.Equal(t, strings.Repeat("e", tt.outputBytes/2), stderr)
			if tt.wantErr == "" {
				require.NoError(t, runErr)
				return
			}
			require.ErrorContains(t, runErr, tt.wantErr)
			requireSingleScaffoldPrefix(t, runErr)
		})
	}

	_, _, err = runner.RunStdout(t.Context(), Command{})
	require.ErrorContains(t, err, "command name is empty")
}

// TestRunRefusesInvalidLimitsAndCommands verifies negative bounds, empty names, and zero-value runners fail closed.
func TestRunRefusesInvalidLimitsAndCommands(t *testing.T) {
	t.Parallel()
	requireGitTool(t)
	runner, err := NewRunner(t.Context())
	require.NoError(t, err)
	marker, name, args := blockingHelper(t)

	_, err = runner.Run(t.Context(), Command{Name: name, Args: args, Timeout: -time.Second})
	require.ErrorContains(t, err, "negative timeout")
	requireSingleScaffoldPrefix(t, err)
	require.NoFileExists(t, marker)

	_, err = runner.Run(t.Context(), Command{Name: name, Args: args, OutputLimit: -1})
	require.ErrorContains(t, err, "negative output limit")
	requireSingleScaffoldPrefix(t, err)
	require.NoFileExists(t, marker)

	_, err = runner.Run(t.Context(), Command{})
	require.ErrorContains(t, err, "command name is empty")
	requireSingleScaffoldPrefix(t, err)

	for _, uninitialized := range []*Runner{nil, {}} {
		_, err = uninitialized.Run(t.Context(), Command{Name: name, Args: args})
		require.ErrorContains(t, err, "not initialized")
		requireSingleScaffoldPrefix(t, err)
	}

	okName, okArgs := helperCommand("output", 16, 0)
	out, err := runner.Run(t.Context(), Command{Name: okName, Args: okArgs})
	require.NoError(t, err)
	require.Equal(t, strings.Repeat("o", 8)+strings.Repeat("e", 8), out)
}

// TestRunnerStripsLocalGitEnvAndKeepsIdentityAndSSH verifies Git local vars are removed while user vars remain.
func TestRunnerStripsLocalGitEnvAndKeepsIdentityAndSSH(t *testing.T) {
	requireGitTool(t)
	localNames := queryGitLocalEnvVars(t)
	require.NotEmpty(t, localNames)
	for index, name := range localNames {
		key := name
		if runtime.GOOS == "windows" && index%2 == 1 {
			key = strings.ToLower(name)
		}
		t.Setenv(key, "0")
	}
	homeDir := filepath.Join(t.TempDir(), "home")
	wantPath := os.Getenv("PATH")
	require.NotEmpty(t, wantPath)
	t.Setenv("HOME", homeDir)
	t.Setenv("GIT_AUTHOR_NAME", "Ada Lovelace")
	t.Setenv("GIT_SSH_COMMAND", "ssh -o BatchMode=yes")

	runner, err := NewRunner(t.Context())
	require.NoError(t, err)
	require.Equal(t, localNames, runner.localEnvVars)

	name, args := helperCommand("env", 0, 0)
	out, err := runner.Run(t.Context(), Command{
		Name:        name,
		Args:        args,
		OutputLimit: 1 << 20,
	})
	require.NoError(t, err)

	childEnv := parseNullEnv(out)
	assertVarsAbsent(t, childEnv, localNames)
	require.Equal(t, homeDir, childEnv["HOME"])
	require.Equal(t, wantPath, lookupEnvPlatform(childEnv, "PATH"))
	require.Equal(t, "Ada Lovelace", childEnv["GIT_AUTHOR_NAME"])
	require.Equal(t, "ssh -o BatchMode=yes", childEnv["GIT_SSH_COMMAND"])
}

// TestRunLowerCaseGitDir verifies that only Windows treats git_dir as GIT_DIR.
func TestRunLowerCaseGitDir(t *testing.T) {
	t.Setenv("git_dir", "lower-case")
	childEnv := runEnvWithoutDir(t)
	if runtime.GOOS == "windows" {
		assertVarsAbsent(t, childEnv, []string{"git_dir"})
		return
	}
	require.Equal(t, "lower-case", childEnv["git_dir"])
}

// TestRunIsolatesChildGitFromParentGitDir verifies a child git operates in Command.Dir despite parent GIT_DIR.
func TestRunIsolatesChildGitFromParentGitDir(t *testing.T) {
	requireGitTool(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	// Run joins stderr into the output, so a developer's GIT_TRACE would end up in the path below.
	t.Setenv("GIT_TRACE", "0")

	otherRepo := makeTempSubdir(t, "other")
	ownRepo := makeTempSubdir(t, "own")

	setupRunner, err := NewRunner(t.Context())
	require.NoError(t, err)
	_, err = setupRunner.Run(t.Context(), Command{Name: "git", Args: []string{"init", "-q"}, Dir: otherRepo})
	require.NoError(t, err)
	_, err = setupRunner.Run(t.Context(), Command{Name: "git", Args: []string{"init", "-q"}, Dir: ownRepo})
	require.NoError(t, err)

	t.Setenv("GIT_DIR", filepath.Join(otherRepo, ".git"))
	runner, err := NewRunner(t.Context())
	require.NoError(t, err)

	probeFile := filepath.Join(ownRepo, "probe.txt")
	require.NoError(t, os.WriteFile(probeFile, []byte("own\n"), 0o600))
	_, err = runner.Run(t.Context(), Command{Name: "git", Args: []string{"add", "probe.txt"}, Dir: ownRepo})
	require.NoError(t, err)

	topOut, err := runner.Run(
		t.Context(),
		Command{Name: "git", Args: []string{"rev-parse", "--show-toplevel"}, Dir: ownRepo},
	)
	require.NoError(t, err)
	gotTop, err := filepath.EvalSymlinks(strings.TrimSpace(topOut))
	require.NoError(t, err)
	require.Equal(t, ownRepo, gotTop)
	require.FileExists(t, filepath.Join(ownRepo, ".git", "index"))
	require.NoFileExists(t, filepath.Join(otherRepo, ".git", "index"))
}

// TestNewRunnerFailsWhenGitMissingFromPath verifies NewRunner fails closed without a fallback when git is absent.
func TestNewRunnerFailsWhenGitMissingFromPath(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	runner, err := NewRunner(t.Context())

	require.Error(t, err)
	require.Nil(t, runner)
	requireSingleScaffoldPrefix(t, err)
}

// TestNewRunnerRejectsInvalidGitBootstrap verifies NewRunner rejects non-zero, empty, invalid, and truncated lists.
func TestNewRunnerRejectsInvalidGitBootstrap(t *testing.T) {
	fakeBinDir := installFakeGit(t)
	t.Setenv("PATH", fakeBinDir)

	for _, tt := range []struct {
		name     string
		mode     string
		wantText string
		wantExit bool
	}{
		{name: "non-zero exit", mode: "nonzero", wantText: "simulated git failure", wantExit: true},
		{name: "empty list", mode: "empty", wantText: "returned empty list"},
		{name: "invalid variable name", mode: "invalid-line", wantText: "invalid environment variable name"},
		{name: "truncated output", mode: "truncated", wantText: "--local-env-vars output truncated"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(fakeGitModeEnv, tt.mode)

			runner, err := NewRunner(t.Context())

			require.ErrorContains(t, err, tt.wantText)
			require.Nil(t, runner)
			requireSingleScaffoldPrefix(t, err)
			if tt.wantExit {
				var exitErr *exec.ExitError
				require.ErrorAs(t, err, &exitErr)
			}
		})
	}
}

// TestNewRunnerIgnoresGitWarnings verifies text on stderr does not enter the variable list.
func TestNewRunnerIgnoresGitWarnings(t *testing.T) {
	t.Setenv("PATH", installFakeGit(t))
	t.Setenv(fakeGitModeEnv, "warning")

	runner, err := NewRunner(t.Context())

	require.NoError(t, err)
	require.Equal(t, []string{"GIT_DIR", "GIT_WORK_TREE"}, runner.localEnvVars)
}

// TestRunSetsPWDForDir verifies a child started in Dir does not inherit the parent's PWD.
func TestRunSetsPWDForDir(t *testing.T) {
	requireGitTool(t)
	t.Setenv("PWD", t.TempDir())
	dir := makeTempSubdir(t, "work")
	runner, err := NewRunner(t.Context())
	require.NoError(t, err)
	t.Chdir(filepath.Dir(dir))
	name, args := helperCommand("env", 0, 0)

	for _, given := range []string{dir, filepath.Base(dir)} {
		out, runErr := runner.Run(t.Context(), Command{Name: name, Args: args, Dir: given, OutputLimit: 1 << 20})

		require.NoError(t, runErr)
		require.Equal(t, dir, parseNullEnv(out)["PWD"], "Dir %q", given)
	}
}

// TestRunPreservesPWDForEmptyDir verifies that an empty Dir leaves the parent's PWD untouched.
func TestRunPreservesPWDForEmptyDir(t *testing.T) {
	parentPWD := t.TempDir()
	t.Setenv("PWD", parentPWD)
	require.Equal(t, parentPWD, lookupEnvPlatform(runEnvWithoutDir(t), "PWD"))
}

// runEnvWithoutDir returns the child environment captured through a fresh runner with no Dir override.
func runEnvWithoutDir(t *testing.T) map[string]string {
	t.Helper()
	requireGitTool(t)
	runner, err := NewRunner(t.Context())
	require.NoError(t, err)
	name, args := helperCommand("env", 0, 0)

	out, err := runner.Run(t.Context(), Command{Name: name, Args: args, OutputLimit: 1 << 20})
	require.NoError(t, err)
	return parseNullEnv(out)
}

// TestNewRunnerHonorsBootstrapDeadline verifies the bootstrap git lookup obeys caller context deadlines.
func TestNewRunnerHonorsBootstrapDeadline(t *testing.T) {
	fakeBinDir := installFakeGit(t)
	marker := filepath.Join(t.TempDir(), "git-started")
	t.Setenv("PATH", fakeBinDir)
	t.Setenv(fakeGitModeEnv, "block")
	t.Setenv(fakeGitMarkerEnv, marker)

	ctx, cancel := context.WithTimeout(t.Context(), helperDeadline)
	defer cancel()
	started := time.Now()

	runner, err := NewRunner(ctx)

	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Nil(t, runner)
	requireSingleScaffoldPrefix(t, err)
	require.Less(t, time.Since(started), helperBlockFor/2)
	require.FileExists(t, marker)
}

// TestNewRunnerQueriesGitOnce verifies git rev-parse --local-env-vars runs only during NewRunner construction.
func TestNewRunnerQueriesGitOnce(t *testing.T) {
	fakeBinDir := installFakeGit(t)
	logPath := filepath.Join(t.TempDir(), "git-calls.log")
	t.Setenv("PATH", fakeBinDir)
	t.Setenv(fakeGitModeEnv, "ok")
	t.Setenv(fakeGitLogEnv, logPath)
	t.Setenv("GIT_DIR", "decoy")

	runner, err := NewRunner(t.Context())
	require.NoError(t, err)

	name, args := helperCommand("output", 4, 0)
	_, err = runner.Run(t.Context(), Command{Name: name, Args: args})
	require.NoError(t, err)
	_, err = runner.Run(t.Context(), Command{Name: name, Args: args})
	require.NoError(t, err)

	raw, err := os.ReadFile(logPath)
	require.NoError(t, err)
	require.Equal(t, []string{"rev-parse --local-env-vars"}, strings.Split(strings.TrimSpace(string(raw)), "\n"))
}

// TestFilterEnvCaseSensitivity verifies exact matching on Unix and case-insensitive matching on Windows.
func TestFilterEnvCaseSensitivity(t *testing.T) {
	t.Parallel()
	input := []string{
		"GIT_DIR=/repo/.git",
		"git_dir=/lower/.git",
		"Git_Work_Tree=/mixed",
		"HOME=/home/user",
		"PATH=/usr/bin",
		"GIT_AUTHOR_NAME=Ada",
		"GIT_SSH_COMMAND=ssh",
		"=C:=C:\\work",
	}
	blocked := []string{"GIT_DIR", "GIT_WORK_TREE"}

	exact := filterEnv(input, blocked, false)
	require.Equal(t, []string{
		"git_dir=/lower/.git",
		"Git_Work_Tree=/mixed",
		"HOME=/home/user",
		"PATH=/usr/bin",
		"GIT_AUTHOR_NAME=Ada",
		"GIT_SSH_COMMAND=ssh",
		"=C:=C:\\work",
	}, exact)

	folded := filterEnv(input, blocked, true)
	require.Equal(t, []string{
		"HOME=/home/user",
		"PATH=/usr/bin",
		"GIT_AUTHOR_NAME=Ada",
		"GIT_SSH_COMMAND=ssh",
		"=C:=C:\\work",
	}, folded)

	require.Equal(t, []string{"BARE"}, filterEnv([]string{"BARE", "GIT_DIR"}, blocked, false))

	empty := filterEnv([]string{"GIT_DIR=/repo/.git"}, blocked, false)
	require.NotNil(t, empty)
	require.Empty(t, empty)
}

// TestResolveLimitsDefaults verifies zero bounds take the documented defaults and set bounds stay.
func TestResolveLimitsDefaults(t *testing.T) {
	t.Parallel()
	timeout, limit, err := resolveLimits(0, 0)
	require.NoError(t, err)
	require.Equal(t, 5*time.Minute, timeout)
	require.Equal(t, 64<<10, limit)

	timeout, limit, err = resolveLimits(time.Second, 7)
	require.NoError(t, err)
	require.Equal(t, time.Second, timeout)
	require.Equal(t, 7, limit)
}

// TestBoundedOutputKeepsMemoryBounded verifies bytes past the limit are not stored.
func TestBoundedOutputKeepsMemoryBounded(t *testing.T) {
	t.Parallel()
	output := &boundedCommandOutput{limit: 8}
	for range 3 {
		written, err := output.Write([]byte("123456"))
		require.NoError(t, err)
		require.Equal(t, 6, written)
	}
	require.Len(t, output.bytes, 8)
	require.True(t, output.isTruncated())
}

// TestParseLocalEnvVars verifies CRLF handling and rejection of empty or non-identifier variable lines.
func TestParseLocalEnvVars(t *testing.T) {
	t.Parallel()
	got, err := parseLocalEnvVars("GIT_DIR\r\nGIT_WORK_TREE\r\n")
	require.NoError(t, err)
	require.Equal(t, []string{"GIT_DIR", "GIT_WORK_TREE"}, got)

	for _, bad := range []string{"", "\n", "\r\n", "GIT_DIR\n\nGIT_WORK_TREE\n", "1BAD\n", "GIT_DIR=1\n", "GIT-DIR\n"} {
		_, parseErr := parseLocalEnvVars(bad)
		require.Error(t, parseErr, "expected error for %q", bad)
		requireSingleScaffoldPrefix(t, parseErr)
	}
}

// TestRunnerHelperProcess acts as the cross-platform child executable for timeout, output, and env tests.
func TestRunnerHelperProcess(t *testing.T) {
	t.Parallel()
	args, ok := helperTrailingArgs(os.Args)
	if !ok {
		return
	}
	switch args[0] {
	case "block":
		runBlockingMode(args)
	case "orphan":
		runOrphanMode(args)
	case "output":
		runOutputMode(args)
	case "env":
		_, _ = fmt.Fprint(os.Stdout, strings.Join(os.Environ(), "\x00"))
		os.Exit(0)
	default:
		panic("unknown helper mode")
	}
}

// helperCommand constructs argv to re-invoke the test binary in TestRunnerHelperProcess mode.
func helperCommand(mode string, outputBytes, exitCode int) (string, []string) {
	return os.Args[0], []string{
		"-test.run=TestRunnerHelperProcess",
		"--",
		mode,
		strconv.Itoa(outputBytes),
		strconv.Itoa(exitCode),
	}
}

// blockingHelper prepares a helper command that writes a start marker file before sleeping.
func blockingHelper(t *testing.T) (string, string, []string) {
	t.Helper()
	marker := filepath.Join(t.TempDir(), "started")
	name, args := helperCommand("block", 0, 0)
	return marker, name, append(args, marker)
}

// helperTrailingArgs extracts arguments following the "--" separator when running as a child helper.
func helperTrailingArgs(all []string) ([]string, bool) {
	for index, arg := range all {
		if arg == "--" && index+1 < len(all) {
			return all[index+1:], true
		}
	}
	return nil, false
}

// runBlockingMode signals readiness via an optional marker file and sleeps until killed by deadline.
func runBlockingMode(args []string) {
	_, _ = fmt.Fprint(os.Stdout, blockingOutput)
	if len(args) > 3 {
		if err := os.WriteFile(args[3], nil, 0o600); err != nil {
			panic(err)
		}
	}
	// A pending timer keeps the runtime deadlock detector quiet; select {} exits 2 in cgo-free binaries.
	time.Sleep(helperBlockFor)
}

// runOrphanMode leaves a blocking child behind that holds the output named by args[4], records its process ID and exits with args[2].
func runOrphanMode(args []string) {
	name, childArgs := helperCommand("block", 0, 0)
	child := exec.CommandContext(context.Background(), name, childArgs...)
	if args[4] != "stderr" {
		child.Stdout = os.Stdout
	}
	if args[4] != "stdout" {
		child.Stderr = os.Stderr
	}
	exitCode, err := strconv.Atoi(args[2])
	if err != nil {
		panic(err)
	}
	if err = child.Start(); err != nil {
		panic(err)
	}
	if err = os.WriteFile(args[3], []byte(strconv.Itoa(child.Process.Pid)), 0o600); err != nil {
		panic(err)
	}
	os.Exit(exitCode)
}

// killRecordedProcess ends the process whose ID runOrphanMode wrote to pidFile.
func killRecordedProcess(t *testing.T, pidFile string) {
	t.Helper()
	raw, err := os.ReadFile(pidFile) // #nosec G304 -- path is built by the test
	require.NoError(t, err)
	pid, err := strconv.Atoi(string(raw))
	require.NoError(t, err)
	process, err := os.FindProcess(pid)
	require.NoError(t, err)
	require.NoError(t, process.Kill())
}

// runOutputMode writes combined stdout and stderr bytes totaling args[1] and exits with args[2].
func runOutputMode(args []string) {
	outputBytes, err := strconv.Atoi(args[1])
	if err != nil {
		panic(err)
	}
	exitCode, err := strconv.Atoi(args[2])
	if err != nil {
		panic(err)
	}
	half := outputBytes / 2
	_, _ = fmt.Fprint(os.Stdout, strings.Repeat("o", half))
	_, _ = fmt.Fprint(os.Stderr, strings.Repeat("e", outputBytes-half))
	os.Exit(exitCode)
}

// isFakeGitInvocation reports whether the current process was launched under the executable name git.
func isFakeGitInvocation() bool {
	base := strings.ToLower(filepath.Base(os.Args[0]))
	return strings.TrimSuffix(base, ".exe") == "git"
}

// runFakeGit simulates git rev-parse --local-env-vars responses and failure modes without a shell.
func runFakeGit(mode string) {
	recordFakeGitCall()
	switch mode {
	case "ok":
		_, _ = fmt.Fprint(os.Stdout, "GIT_DIR\nGIT_WORK_TREE\n")
		os.Exit(0)
	case "warning":
		_, _ = fmt.Fprint(os.Stderr, "warning: simulated git warning\n")
		_, _ = fmt.Fprint(os.Stdout, "GIT_DIR\nGIT_WORK_TREE\n")
		os.Exit(0)
	case "nonzero":
		_, _ = fmt.Fprint(os.Stderr, "fatal: simulated git failure\n")
		os.Exit(128)
	case "empty":
		os.Exit(0)
	case "invalid-line":
		_, _ = fmt.Fprint(os.Stdout, "GIT_DIR\nNOT=AN_ENV_NAME\n")
		os.Exit(0)
	case "truncated":
		_, _ = fmt.Fprint(os.Stdout, strings.Repeat("GIT_VAR\n", defaultOutputLimit/8+1))
		os.Exit(0)
	case "block":
		runFakeGitBlock()
	default:
		os.Exit(2)
	}
}

// recordFakeGitCall appends one line per fake-git invocation when call logging is enabled.
func recordFakeGitCall() {
	logPath := os.Getenv(fakeGitLogEnv)
	if logPath == "" {
		return
	}
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		panic(err)
	}
	_, _ = fmt.Fprintln(f, strings.Join(os.Args[1:], " "))
	_ = f.Close()
}

// runFakeGitBlock signals bootstrap start via a marker file and blocks to exercise bootstrap deadlines.
func runFakeGitBlock() {
	if marker := os.Getenv(fakeGitMarkerEnv); marker != "" {
		if err := os.WriteFile(marker, nil, 0o600); err != nil {
			panic(err)
		}
	}
	time.Sleep(helperBlockFor)
	os.Exit(0)
}

// installFakeGit copies the test binary because some Windows file systems refuse to delete a link to a running image.
func installFakeGit(t *testing.T) string {
	t.Helper()
	exePath, err := os.Executable()
	require.NoError(t, err)
	binDir := filepath.Join(t.TempDir(), "fakebin")
	require.NoError(t, os.MkdirAll(binDir, 0o750))
	name := "git"
	if runtime.GOOS == "windows" {
		name = "git.exe"
	}
	copyFileExecutable(t, exePath, filepath.Join(binDir, name))
	return binDir
}

// copyFileExecutable creates a private executable copy for the test.
func copyFileExecutable(t *testing.T, srcPath, dstPath string) {
	t.Helper()
	src, err := os.Open(srcPath)
	require.NoError(t, err)
	defer func() { _ = src.Close() }()
	dst, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o700)
	require.NoError(t, err)
	_, copyErr := io.Copy(dst, src)
	closeErr := dst.Close()
	require.NoError(t, copyErr)
	require.NoError(t, closeErr)
}

// requireGitTool skips tests that require a real git installation when git is absent from PATH.
func requireGitTool(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git executable not found on PATH")
	}
}

// queryGitLocalEnvVars returns the authoritative repository-local variable list from the host git binary.
func queryGitLocalEnvVars(t *testing.T) []string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", "rev-parse", "--local-env-vars").Output()
	require.NoError(t, err)
	names, err := parseLocalEnvVars(string(out))
	require.NoError(t, err)
	return names
}

// parseNullEnv decodes a NUL-separated os.Environ stream into a key-value map.
func parseNullEnv(raw string) map[string]string {
	result := make(map[string]string)
	if raw == "" {
		return result
	}
	for entry := range strings.SplitSeq(raw, "\x00") {
		key, val, ok := strings.Cut(entry, "=")
		if ok {
			result[key] = val
		}
	}
	return result
}

// assertVarsAbsent fails the test if any listed variable name appears in the child environment.
func assertVarsAbsent(t *testing.T, env map[string]string, names []string) {
	t.Helper()
	for _, name := range names {
		for key := range env {
			if runtime.GOOS == "windows" && strings.EqualFold(key, name) {
				t.Fatalf("local git variable %s present as %s in child environment", name, key)
			}
			if key == name {
				t.Fatalf("local git variable %s leaked into child environment", name)
			}
		}
	}
}

// lookupEnvPlatform reads target from env, falling back to case-insensitive lookup on Windows.
func lookupEnvPlatform(env map[string]string, target string) string {
	if val, ok := env[target]; ok {
		return val
	}
	if runtime.GOOS == "windows" {
		for key, val := range env {
			if strings.EqualFold(key, target) {
				return val
			}
		}
	}
	return ""
}

// makeTempSubdir creates and symlink-resolves a temporary directory so path comparisons match git rev-parse.
func makeTempSubdir(t *testing.T, sub string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), sub)
	require.NoError(t, os.MkdirAll(dir, 0o750))
	resolved, err := filepath.EvalSymlinks(dir)
	require.NoError(t, err)
	return resolved
}

// requireSingleScaffoldPrefix asserts that err is wrapped with "scaffold: " exactly once.
func requireSingleScaffoldPrefix(t *testing.T, err error) {
	t.Helper()
	require.True(t, strings.HasPrefix(err.Error(), "scaffold: "), "missing scaffold prefix: %v", err)
	require.Equal(t, 1, strings.Count(err.Error(), "scaffold: "), "duplicate scaffold prefix: %v", err)
}
