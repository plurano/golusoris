// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

//go:build unix

package scaffold

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const fifoCheckTimeout = 3 * time.Second

type fifoMigrationResult struct {
	err error
}

// TestBumpMoved_moduleFIFO rejects named pipes before parsing go.mod or backing up go.sum.
//
//nolint:paralleltest // Mutates environment and process working directory.
func TestBumpMoved_moduleFIFO(t *testing.T) {
	requireGoTool(t)
	for _, name := range []string{"go.mod", "go.sum"} {
		t.Run(name, func(t *testing.T) {
			dir := setupConsumerWithFirstGoFile(t)
			configureBumpEnv(t, "off", dir)
			if name == "go.mod" {
				require.NoError(t, os.Remove(name))
			}
			require.NoError(t, syscall.Mkfifo(name, 0o600))
			before := readFileState(t, "a_first.go")
			temp := isolateRecoveryTemp(t)
			err := runMovedMigrationBounded(t, name, fifoCheckTimeout)
			require.ErrorIs(t, err, errNonRegularSource)
			require.ErrorContains(t, err, name)
			assertFileStateEqual(t, "a_first.go", before)
			require.Empty(t, recoveryDirs(t, temp))
		})
	}
}

// TestBumpMoved_fifoAndNonRegularTargetRefused verifies a .go FIFO or symlink to FIFO is refused before edits without hanging.
//
//nolint:paralleltest // Mutates environment and process working directory.
func TestBumpMoved_fifoAndNonRegularTargetRefused(t *testing.T) {
	requireGoTool(t)
	runDirectFIFORefusalCase(t)
	runSymlinkToFIFORefusalCase(t)
}

// runDirectFIFORefusalCase verifies a direct .go named pipe is refused by name before editing earlier files.
func runDirectFIFORefusalCase(t *testing.T) {
	t.Helper()
	proxyURL := setupMovedBumpProxy(t)
	consumerDir := setupConsumerWithFirstGoFile(t)
	fifoPath := filepath.Join(consumerDir, "z_fifo.go")
	require.NoError(t, syscall.Mkfifo(fifoPath, 0o600))
	configureBumpEnv(t, proxyURL, consumerDir)

	modBefore := readFileState(t, "go.mod")
	firstBefore := readFileState(t, "a_first.go")

	err := runMovedMigrationBounded(t, fifoPath, fifoCheckTimeout)
	require.Error(t, err)
	require.ErrorContains(t, err, "z_fifo.go")
	assertFileStateEqual(t, "go.mod", modBefore)
	assertFileStateEqual(t, "a_first.go", firstBefore)
}

// runSymlinkToFIFORefusalCase verifies a .go symlink targeting a FIFO inside the module is refused before edits.
func runSymlinkToFIFORefusalCase(t *testing.T) {
	t.Helper()
	proxyURL := setupMovedBumpProxy(t)
	consumerDir := setupConsumerWithFirstGoFile(t)
	rawFIFO := filepath.Join(consumerDir, "internal", "stream.pipe")
	require.NoError(t, os.MkdirAll(filepath.Dir(rawFIFO), 0o750))
	require.NoError(t, syscall.Mkfifo(rawFIFO, 0o600))
	linkPath := filepath.Join(consumerDir, "z_fifo_link.go")
	require.NoError(t, os.Symlink(filepath.Join("internal", "stream.pipe"), linkPath))
	configureBumpEnv(t, proxyURL, consumerDir)

	modBefore := readFileState(t, "go.mod")
	firstBefore := readFileState(t, "a_first.go")

	err := runMovedMigrationBounded(t, rawFIFO, fifoCheckTimeout)
	require.Error(t, err)
	require.ErrorContains(t, err, "z_fifo_link.go")
	assertFileStateEqual(t, "go.mod", modBefore)
	assertFileStateEqual(t, "a_first.go", firstBefore)
}

// setupConsumerWithFirstGoFile creates a minimal moved-framework consumer with an early-sorted regular Go file.
func setupConsumerWithFirstGoFile(t *testing.T) string {
	t.Helper()
	consumerDir := filepath.Join(t.TempDir(), "consumer")
	writeConsumerFile(
		t,
		consumerDir,
		"go.mod",
		"module example.com/consumer\n\ngo 1.22\n\nrequire github.com/golusoris/golusoris v0.1.0\n",
		0o640,
	)
	writeConsumerFile(
		t,
		consumerDir,
		"a_first.go",
		"package main\n\nimport \"github.com/golusoris/golusoris\"\n\nfunc main() { println(golusoris.Version) }\n",
		0o640,
	)
	return consumerDir
}

// wakeFIFO opens and closes fifoPath non-blockingly so any wedged reader wakes up and returns.
func wakeFIFO(fifoPath string) {
	fd, err := syscall.Open(fifoPath, syscall.O_RDWR|syscall.O_NONBLOCK, 0)
	if err == nil {
		_ = syscall.Close(fd)
	}
}

// runMovedMigrationBounded runs migrateMovedModule and drains the goroutine before failing if limit expires.
func runMovedMigrationBounded(t *testing.T, fifoPath string, limit time.Duration) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), limit)
	defer cancel()
	runner := newBumpRunner(t)
	done := make(chan fifoMigrationResult, 1)
	go func() {
		_, err := migrateMovedModule(ctx, runner, movedFrameworkPath, "v0.2.0")
		done <- fifoMigrationResult{err: err}
	}()
	select {
	case res := <-done:
		return res.err
	case <-time.After(limit):
		wakeFIFO(fifoPath)
		<-done
		t.Fatalf("migrateMovedModule hung past %s", limit)
		return nil
	}
}

// TestBumpMoved_sigintDuringGoStepRollsBack verifies SIGINT during `go get` prevents `go mod tidy` and restores all files.
//
//nolint:paralleltest // Spawns signal-targeted subprocess against temporary module state.
func TestBumpMoved_sigintDuringGoStepRollsBack(t *testing.T) {
	requireGoTool(t)
	proxyURL := setupMovedBumpProxy(t)
	consumerDir := setupMovedV2Consumer(t)
	logFile, startedFile := installBlockingGetGoShim(t)

	modBefore := readFileState(t, filepath.Join(consumerDir, "go.mod"))
	mainBefore := readFileState(t, filepath.Join(consumerDir, "main.go"))
	testBefore := readFileState(t, filepath.Join(consumerDir, "main_test.go"))

	temp := isolateRecoveryTemp(t)
	child := startSigintBumpSubprocess(t, proxyURL, consumerDir)
	waitForMarkerFile(t, startedFile, 15*time.Second)
	require.Contains(t, string(readFileState(t, filepath.Join(consumerDir, "main.go")).data), movedFrameworkPath)
	require.NoError(t, child.Process.Signal(os.Interrupt))

	waitErr := child.Wait()
	require.Error(t, waitErr)
	require.Len(t, recoveryDirs(t, temp), 1)

	invocations := string(readFileState(t, logFile).data)
	require.Contains(t, invocations, "get github.com/plurano/golusoris@v0.2.0")
	require.NotContains(t, invocations, "mod tidy")
	assertFileStateEqual(t, filepath.Join(consumerDir, "go.mod"), modBefore)
	assertFileStateEqual(t, filepath.Join(consumerDir, "main.go"), mainBefore)
	assertFileStateEqual(t, filepath.Join(consumerDir, "main_test.go"), testBefore)
	require.NoFileExists(t, filepath.Join(consumerDir, "go.sum"))
}

// startSigintBumpSubprocess starts a helper test process running bumpFramework inside consumerDir.
func startSigintBumpSubprocess(t *testing.T, proxyURL, consumerDir string) *exec.Cmd {
	t.Helper()
	child := exec.CommandContext(
		t.Context(),
		os.Args[0],
		"-test.run=TestBumpMovedSigintHelperProcess",
		"--",
		"run-moved-bump",
	)
	child.Dir = consumerDir
	child.Env = append(os.Environ(),
		"GOPROXY="+proxyURL,
		"GOFLAGS=-mod=mod -modcacherw",
		"GOMODCACHE="+filepath.Join(t.TempDir(), "modcache"),
		"GOSUMDB=off",
		"GONOSUMDB=",
		"GOPRIVATE=",
		"GOTOOLCHAIN=local",
		"GOWORK=off",
	)
	require.NoError(t, child.Start())
	return child
}

// TestBumpMovedSigintHelperProcess runs bumpFramework in a child process so SIGINT handling can be verified safely.
func TestBumpMovedSigintHelperProcess(t *testing.T) {
	t.Parallel()
	idx := helperArgsSeparatorIndex()
	if idx < 0 || len(os.Args) <= idx+1 || os.Args[idx+1] != "run-moved-bump" {
		return
	}
	err := bumpFramework(t.Context(), movedFrameworkPath, "v0.2.0")
	if err != nil {
		if strings.Contains(err.Error(), context.Canceled.Error()) {
			os.Exit(3)
		}
		os.Exit(4)
	}
	os.Exit(0)
}
