// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package fssnap

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Copies of this test binary work as fake CLI tools because shell scripts have no Windows executable form.
const (
	fakeToolEnv   = "GOLUSORIS_FSSNAP_FAKE_TOOL"
	fakeArgsEnv   = "GOLUSORIS_FSSNAP_FAKE_ARGS"
	fakeStdoutEnv = "GOLUSORIS_FSSNAP_FAKE_STDOUT"
)

func TestMain(m *testing.M) {
	if code, handled := runFakeTool(); handled {
		os.Exit(code)
	}
	os.Exit(m.Run())
}

// runFakeTool handles only an installed CLI copy with a selected fixture mode.
func runFakeTool() (int, bool) {
	if !isFakeToolCopy() {
		return 0, false
	}
	switch mode := os.Getenv(fakeToolEnv); mode {
	case "1", "warn":
		if _, err := os.Stderr.WriteString("fixture diagnostic\n"); err != nil {
			return 3, true
		}
		if mode == "warn" {
			return recordFakeCall(), true
		}
		return 7, true
	case "wait":
		if code := recordFakeCall(); code != 0 {
			return code, true
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		<-ctx.Done()
		return 0, true
	case "ok":
		return recordFakeCall(), true
	default:
		return 0, false
	}
}

// isFakeToolCopy reports whether this process runs from an installed tool copy, so a stray env in the test runner is ignored.
func isFakeToolCopy() bool {
	self, err := os.Executable()
	if err != nil {
		return false
	}
	name := strings.TrimSuffix(filepath.Base(self), ".exe")
	return name == string(toolZFS) || name == string(toolBtrfs)
}

// recordFakeCall appends one JSON line per invocation, so a repeated call with the same argv stays visible.
func recordFakeCall() int {
	line, err := json.Marshal(os.Args[1:])
	if err != nil {
		return 2
	}
	file, err := os.OpenFile(os.Getenv(fakeArgsEnv), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return 2
	}
	_, writeErr := file.Write(append(line, '\n'))
	if closeErr := file.Close(); writeErr != nil || closeErr != nil {
		return 2
	}
	if _, err := os.Stdout.WriteString(os.Getenv(fakeStdoutEnv)); err != nil {
		return 2
	}
	return 0
}

// installFakeTool copies this test binary into dir under the executable name PATH lookup resolves for name.
func installFakeTool(t *testing.T, dir string, name tool) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable(): %v", err)
	}
	binary, err := os.ReadFile(self)
	if err != nil {
		t.Fatalf("read test binary: %v", err)
	}
	file := string(name)
	if runtime.GOOS == "windows" {
		file += ".exe"
	}
	if err := os.WriteFile(filepath.Join(dir, file), binary, 0o700); err != nil {
		t.Fatalf("write fake %s: %v", name, err)
	}
}

func useFakeTool(t *testing.T, name tool, stdout string) (argsFile string) {
	t.Helper()
	dir := t.TempDir()
	installFakeTool(t, dir, name)
	argsFile = filepath.Join(dir, "args.txt")
	t.Setenv("PATH", dir)
	t.Setenv(fakeToolEnv, "ok")
	t.Setenv(fakeArgsEnv, argsFile)
	t.Setenv(fakeStdoutEnv, stdout)
	return argsFile
}

// fakeCalls returns the argv of every fake tool invocation, in order.
func fakeCalls(t *testing.T, argsFile string) [][]string {
	t.Helper()
	data, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatalf("read fake tool args: %v", err)
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	calls := make([][]string, 0, len(lines))
	for _, line := range lines {
		var args []string
		if err := json.Unmarshal([]byte(line), &args); err != nil {
			t.Fatalf("decode fake tool args %q: %v", line, err)
		}
		calls = append(calls, args)
	}
	return calls
}

func readFakeArgs(t *testing.T, argsFile string) []string {
	t.Helper()
	calls := fakeCalls(t, argsFile)
	if len(calls) != 1 {
		t.Fatalf("fake tool ran %d times, want 1: %q", len(calls), calls)
	}
	return calls[0]
}

//nolint:paralleltest // useFakeTool calls t.Setenv (PATH and fake-tool env), which forbids t.Parallel.
func TestFakeToolRecordsEveryCall(t *testing.T) {
	argsFile := useFakeTool(t, toolZFS, "")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for range 2 {
		if err := ZFS.Snapshot(ctx, "tank/data", "daily"); err != nil {
			t.Fatalf("ZFS.Snapshot() error = %v", err)
		}
	}
	want := [][]string{{"snapshot", "tank/data@daily"}, {"snapshot", "tank/data@daily"}}
	if got := fakeCalls(t, argsFile); !reflect.DeepEqual(got, want) {
		t.Fatalf("fake tool calls = %q, want %q", got, want)
	}
}

func TestFakeToolEnvIgnoredByTestRunner(t *testing.T) {
	t.Parallel()
	self, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable(): %v", err)
	}
	argsFile := filepath.Join(t.TempDir(), "args.txt")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, self, "-test.run=^$")
	cmd.Env = append(os.Environ(), fakeToolEnv+"=ok", fakeArgsEnv+"="+argsFile)
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "PASS") {
		t.Fatalf("test runner with %s=ok: err = %v, output %q, want PASS", fakeToolEnv, err, out)
	}
	if _, err := os.Stat(argsFile); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("test runner acted as a fake tool: args file stat err = %v", err)
	}
}

//nolint:paralleltest // useFakeTool calls t.Setenv (PATH and fake-tool env), which forbids t.Parallel.
func TestZFSSnapshotPositive(t *testing.T) {
	argsFile := useFakeTool(t, toolZFS, "")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := ZFS.Snapshot(ctx, "tank/data", "daily"); err != nil {
		t.Fatalf("ZFS.Snapshot() error = %v", err)
	}
	want := []string{"snapshot", "tank/data@daily"}
	if got := readFakeArgs(t, argsFile); !reflect.DeepEqual(got, want) {
		t.Fatalf("ZFS.Snapshot() argv = %q, want %q", got, want)
	}
}

//nolint:paralleltest // useFakeTool calls t.Setenv (PATH and fake-tool env), which forbids t.Parallel.
func TestZFSDestroyPositive(t *testing.T) {
	argsFile := useFakeTool(t, toolZFS, "")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := ZFS.Destroy(ctx, "tank/data@daily"); err != nil {
		t.Fatalf("ZFS.Destroy() error = %v", err)
	}
	want := []string{"destroy", "tank/data@daily"}
	if got := readFakeArgs(t, argsFile); !reflect.DeepEqual(got, want) {
		t.Fatalf("ZFS.Destroy() argv = %q, want %q", got, want)
	}
}

//nolint:paralleltest // useFakeTool calls t.Setenv (PATH and fake-tool env), which forbids t.Parallel.
func TestZFSRollbackPositive(t *testing.T) {
	argsFile := useFakeTool(t, toolZFS, "")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := ZFS.Rollback(ctx, "tank/data@daily"); err != nil {
		t.Fatalf("ZFS.Rollback() error = %v", err)
	}
	want := []string{"rollback", "tank/data@daily"}
	if got := readFakeArgs(t, argsFile); !reflect.DeepEqual(got, want) {
		t.Fatalf("ZFS.Rollback() argv = %q, want %q", got, want)
	}
}

// TestZFSListPositiveAndBoundary checks that diagnostics never become snapshot names.
func TestZFSListPositiveAndBoundary(t *testing.T) {
	tests := []struct {
		name   string
		stdout string
		warn   bool
		want   []string
	}{
		{name: "two snapshots", stdout: "tank/data@a\ntank/data@b\n", want: []string{"tank/data@a", "tank/data@b"}},
		{name: "empty"},
		{name: "warning only", warn: true},
		{name: "blank middle line", stdout: "tank/data@a\n\ntank/data@b\n", want: []string{"tank/data@a", "tank/data@b"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			argsFile := useFakeTool(t, toolZFS, tt.stdout)
			if tt.warn {
				t.Setenv(fakeToolEnv, "warn")
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			got, err := ZFS.List(ctx, "tank/data")
			if err != nil {
				t.Fatalf("ZFS.List() error = %v", err)
			}
			if len(got) != len(tt.want) || (len(got) > 0 && !reflect.DeepEqual(got, tt.want)) {
				t.Fatalf("ZFS.List() = %q, want %q", got, tt.want)
			}
			wantArgs := []string{"list", "-H", "-t", "snapshot", "-o", "name", "-r", "tank/data"}
			if gotArgs := readFakeArgs(t, argsFile); !reflect.DeepEqual(gotArgs, wantArgs) {
				t.Fatalf("ZFS.List() argv = %q, want %q", gotArgs, wantArgs)
			}
		})
	}
}

//nolint:paralleltest // useFakeTool calls t.Setenv (PATH and fake-tool env), which forbids t.Parallel.
func TestBtrfsSnapshotPositive(t *testing.T) {
	argsFile := useFakeTool(t, toolBtrfs, "")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := Btrfs.Snapshot(ctx, "/mnt/data", "/mnt/snaps/d1"); err != nil {
		t.Fatalf("Btrfs.Snapshot() error = %v", err)
	}
	want := []string{"subvolume", "snapshot", "-r", "/mnt/data", "/mnt/snaps/d1"}
	if got := readFakeArgs(t, argsFile); !reflect.DeepEqual(got, want) {
		t.Fatalf("Btrfs.Snapshot() argv = %q, want %q", got, want)
	}
}

//nolint:paralleltest // useFakeTool calls t.Setenv (PATH and fake-tool env), which forbids t.Parallel.
func TestBtrfsDeletePositive(t *testing.T) {
	argsFile := useFakeTool(t, toolBtrfs, "")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := Btrfs.Delete(ctx, "/mnt/snaps/d1"); err != nil {
		t.Fatalf("Btrfs.Delete() error = %v", err)
	}
	want := []string{"subvolume", "delete", "/mnt/snaps/d1"}
	if got := readFakeArgs(t, argsFile); !reflect.DeepEqual(got, want) {
		t.Fatalf("Btrfs.Delete() argv = %q, want %q", got, want)
	}
}

// TestBtrfsListPositiveAndBoundary checks that diagnostics never enter the path parser.
func TestBtrfsListPositiveAndBoundary(t *testing.T) {
	tests := []struct {
		name   string
		stdout string
		warn   bool
		want   []string
	}{
		{name: "one snapshot", stdout: "ID 256 gen 42 top level 5 path snaps/d1\n", want: []string{"snaps/d1"}},
		{name: "warning", warn: true, stdout: "ID 256 gen 42 top level 5 path daily copy\n", want: []string{"daily copy"}},
		{name: "empty"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			argsFile := useFakeTool(t, toolBtrfs, tt.stdout)
			if tt.warn {
				t.Setenv(fakeToolEnv, "warn")
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			got, err := Btrfs.List(ctx, "/mnt/data")
			if err != nil {
				t.Fatalf("Btrfs.List() error = %v", err)
			}
			if len(got) != len(tt.want) || (len(got) > 0 && !reflect.DeepEqual(got, tt.want)) {
				t.Fatalf("Btrfs.List() = %q, want %q", got, tt.want)
			}
			wantArgs := []string{"subvolume", "list", "-r", "-s", "-o", "/mnt/data"}
			if gotArgs := readFakeArgs(t, argsFile); !reflect.DeepEqual(gotArgs, wantArgs) {
				t.Fatalf("Btrfs.List() argv = %q, want %q", gotArgs, wantArgs)
			}
		})
	}
}

func TestZFSSnapshotIncludesToolStderr(t *testing.T) {
	useFakeTool(t, toolZFS, "")
	t.Setenv(fakeToolEnv, "1")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := ZFS.Snapshot(ctx, "tank/data", "daily"); err == nil ||
		!strings.Contains(err.Error(), "fixture diagnostic") {
		t.Fatalf("ZFS.Snapshot() error = %v, want tool stderr", err)
	}
}

//nolint:paralleltest // useFakeTool calls t.Setenv (PATH and fake-tool env), which forbids t.Parallel.
func TestBtrfsListRejectsMalformedToolOutput(t *testing.T) {
	useFakeTool(t, toolBtrfs, "garbage\n")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if got, err := Btrfs.List(ctx, "/mnt/data"); err == nil {
		t.Fatalf("Btrfs.List() = %q, nil error for malformed output", got)
	}
}

func TestZFSListToolFailure(t *testing.T) {
	useFakeTool(t, toolZFS, "")
	t.Setenv(fakeToolEnv, "1")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	got, err := ZFS.List(ctx, "tank/data")
	if err == nil || !strings.Contains(err.Error(), "fixture diagnostic") {
		t.Fatalf("ZFS.List() error = %v, want tool stderr", err)
	}
	if got != nil {
		t.Fatalf("ZFS.List() = %q, want nil on tool failure", got)
	}
}

// TestCommandContextDeadline checks the fallback and an explicitly longer caller budget.
func TestCommandContextDeadline(t *testing.T) {
	t.Parallel()
	parent := context.WithoutCancel(t.Context())
	bounded, cancel := commandContext(parent)
	defer cancel()
	if _, ok := bounded.Deadline(); !ok {
		t.Error("command has no deadline")
	}
	explicit, stop := context.WithTimeout(parent, time.Hour)
	defer stop()
	derived, release := commandContext(explicit)
	defer release()
	want, hasDeadline := explicit.Deadline()
	if !hasDeadline {
		t.Fatal("missing test deadline")
	}
	if got, ok := derived.Deadline(); !ok || !got.Equal(want) {
		t.Errorf("command deadline = %v, want caller deadline %v", got, want)
	}
}

// TestExpiredDeadlinePrecedesLookup exercises every operation without installed tools.
func TestExpiredDeadlinePrecedesLookup(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	ctx, cancel := context.WithTimeout(t.Context(), 0)
	defer cancel()
	check := func(name string, err error) {
		t.Helper()
		if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, exec.ErrNotFound) {
			t.Errorf("%s error = %v, want deadline exceeded before lookup", name, err)
		}
	}
	check("ZFS.Snapshot", ZFS.Snapshot(ctx, "tank/data", "daily"))
	check("ZFS.Destroy", ZFS.Destroy(ctx, "tank/data@daily"))
	check("ZFS.Rollback", ZFS.Rollback(ctx, "tank/data@daily"))
	check("Btrfs.Snapshot", Btrfs.Snapshot(ctx, "/data", "/snap"))
	check("Btrfs.Delete", Btrfs.Delete(ctx, "/snap"))
	zfs, zfsErr := ZFS.List(ctx, "tank/data")
	check("ZFS.List", zfsErr)
	btrfs, btrfsErr := Btrfs.List(ctx, "/data")
	check("Btrfs.List", btrfsErr)
	if zfs != nil || btrfs != nil {
		t.Fatalf("expired lists returned ZFS %q, Btrfs %q", zfs, btrfs)
	}
}

// TestRunningCommandDeadline checks both causes after the tool has actually started.
func TestRunningCommandDeadline(t *testing.T) {
	argsFile := useFakeTool(t, toolZFS, "")
	t.Setenv(fakeToolEnv, "wait")
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	err := ZFS.Snapshot(ctx, "tank/data", "daily")
	if got := readFakeArgs(t, argsFile); !reflect.DeepEqual(got, []string{"snapshot", "tank/data@daily"}) {
		t.Fatalf("unexpected invocation: %q", got)
	}
	if _, ok := errors.AsType[*exec.ExitError](err); !ok || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("ZFS.Snapshot() error = %v, want exit error and deadline exceeded", err)
	}
}

func TestCommandRejectsExecutableOutsideAllowlist(t *testing.T) {
	t.Parallel()
	if _, err := command(context.Background(), tool("sh"), "-c", "true"); err == nil {
		t.Fatal("command() = nil error for executable outside allowlist")
	}
}

// TestCommandUsesFixedExecutable checks the executable, opaque arguments and pipe wait bound.
func TestCommandUsesFixedExecutable(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name tool
		want string
	}{
		{name: toolZFS, want: "zfs"},
		{name: toolBtrfs, want: "btrfs"},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()
			const opaqueArg = "pool/data;touch /tmp/not-executed"
			cmd, err := command(context.Background(), tt.name, "snapshot", opaqueArg)
			if err != nil {
				t.Fatalf("command(): %v", err)
			}
			if got := filepath.Base(cmd.Path); got != tt.want {
				t.Fatalf("command path = %q, want %q", got, tt.want)
			}
			if len(cmd.Args) != 3 || cmd.Args[2] != opaqueArg {
				t.Fatalf("command args = %q, want opaque argument %q", cmd.Args, opaqueArg)
			}
			if cmd.WaitDelay <= 0 {
				t.Fatal("command can wait indefinitely for inherited output pipes")
			}
		})
	}
}

func TestCommandRejectsNilContext(t *testing.T) {
	t.Parallel()
	if _, err := command(nil, toolZFS, "list"); err == nil { //nolint:staticcheck // Deliberately test the nil guard.
		t.Fatal("command() = nil error for nil context")
	}
}

func TestSnapshotOperationsRejectOptionOperands(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tests := []struct {
		name string
		run  func() error
	}{
		{name: "ZFS snapshot dataset", run: func() error { return ZFS.Snapshot(ctx, "-r", "daily") }},
		{name: "ZFS snapshot tag", run: func() error { return ZFS.Snapshot(ctx, "tank/data", "-r") }},
		{name: "ZFS destroy", run: func() error { return ZFS.Destroy(ctx, "-r") }},
		{name: "ZFS rollback", run: func() error { return ZFS.Rollback(ctx, "-R") }},
		{name: "Btrfs source", run: func() error { return Btrfs.Snapshot(ctx, "-r", "/snap") }},
		{name: "Btrfs destination", run: func() error { return Btrfs.Snapshot(ctx, "/data", "-r") }},
		{name: "Btrfs delete", run: func() error { return Btrfs.Delete(ctx, "--recursive") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if err := tt.run(); err == nil || !strings.Contains(err.Error(), "option prefix") {
				t.Fatalf("operation error = %v, want option-prefix rejection", err)
			}
		})
	}
}

func TestZFSOperationsRejectDatasetAndMultiSnapshotTargets(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, target := range []string{
		"tank/data",
		"tank/data@",
		"@daily",
		"tank/data@daily@extra",
		"tank/data@daily,weekly",
		"tank/data@daily%weekly",
		"tank/data#bookmark",
	} {
		if err := ZFS.Destroy(ctx, target); err == nil {
			t.Errorf("ZFS.Destroy(%q) = nil error", target)
		}
		if err := ZFS.Rollback(ctx, target); err == nil {
			t.Errorf("ZFS.Rollback(%q) = nil error", target)
		}
	}
	if err := ZFS.Snapshot(ctx, "tank/data@old", "daily"); err == nil {
		t.Fatal("ZFS.Snapshot() accepted snapshot as dataset")
	}
	if err := ZFS.Snapshot(ctx, "tank/data", "daily,weekly"); err == nil {
		t.Fatal("ZFS.Snapshot() accepted snapshot list as tag")
	}
}

func TestListOperationsRejectOptionOperands(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	if _, err := ZFS.List(ctx, "-r"); err == nil {
		t.Fatal("ZFS.List() = nil error for option operand")
	}
	if _, err := Btrfs.List(ctx, "--sort=path"); err == nil {
		t.Fatal("Btrfs.List() = nil error for option operand")
	}
}

func TestValidateOperandRejectsUnsafeValues(t *testing.T) {
	t.Parallel()
	for _, value := range []string{"", "-r", "path\nname", "path\x00name"} {
		if err := validateOperand("test operand", value); err == nil {
			t.Fatalf("validateOperand(%q) = nil error", value)
		}
	}
	if err := validateOperand("test operand", "snapshots/daily copy"); err != nil {
		t.Fatalf("validateOperand(valid) = %v", err)
	}
}

func TestParseBtrfsListPreservesPaths(t *testing.T) {
	t.Parallel()
	out := "ID 256 gen 42 top level 5 path snapshots/nightly copy\n" +
		"ID 257 gen 43 top level 5 uuid abc path snapshots/path marker path suffix  \n"
	want := []string{"snapshots/nightly copy", "snapshots/path marker path suffix  "}
	got, err := parseBtrfsList(out)
	if err != nil {
		t.Fatalf("parseBtrfsList() error = %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseBtrfsList() = %#v, want %#v", got, want)
	}
}

func TestParseBtrfsListRejectsMalformedOutput(t *testing.T) {
	t.Parallel()
	for _, out := range []string{"ID 256 gen 42 top level 5", "path snapshots/daily", "ID 256 path "} {
		if _, err := parseBtrfsList(out); err == nil {
			t.Fatalf("parseBtrfsList(%q) = nil error", out)
		}
	}
}

func TestBtrfsListArgsFilterBelowPath(t *testing.T) {
	t.Parallel()
	want := []string{"subvolume", "list", "-r", "-s", "-o", "/mnt/data"}
	if got := btrfsListArgs("/mnt/data"); !reflect.DeepEqual(got, want) {
		t.Fatalf("btrfsListArgs() = %q, want %q", got, want)
	}
}

func TestOutputIncludesToolStderr(t *testing.T) {
	dir := t.TempDir()
	installFakeTool(t, dir, toolZFS)
	t.Setenv(fakeToolEnv, "1")
	t.Setenv("PATH", dir)

	if _, err := output(context.Background(), toolZFS, "list"); err == nil ||
		!strings.Contains(err.Error(), "fixture diagnostic") {
		t.Fatalf("output() error = %v, want tool stderr", err)
	}
}
