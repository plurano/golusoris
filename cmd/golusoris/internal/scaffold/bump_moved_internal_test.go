// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package scaffold

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/golusoris/golusoris/core/astx"
)

const (
	movedFrameworkPath = "github.com/plurano/golusoris"
	movedTestTimeout   = 2 * time.Minute
)

type recordedFileState struct {
	data []byte
	perm fs.FileMode
}

// TestBumpMoved_frameworkNotMoved verifies go.mod, go.sum, and Go sources stay byte-identical before normal bump runs.
//
//nolint:paralleltest // Mutates environment and process working directory.
func TestBumpMoved_frameworkNotMoved(t *testing.T) {
	requireGoTool(t)
	proxyURL := setupMovedBumpProxy(t)
	consumerDir := setupConsumerModule(t, "")
	initialSum := "github.com/golusoris/golusoris v0.1.0 h1:placeholder=\n"
	writeConsumerFile(t, consumerDir, "go.sum", initialSum, 0o640)
	configureBumpEnv(t, proxyURL, consumerDir)

	modBefore := readFileState(t, "go.mod")
	sumBefore := readFileState(t, "go.sum")
	mainBefore := readFileState(t, "main.go")

	ctx, cancel := context.WithTimeout(t.Context(), movedTestTimeout)
	defer cancel()
	migrated, err := migrateMovedModule(ctx, newBumpRunner(t), legacyFrameworkPath, "v0.2.0")
	require.NoError(t, err)
	require.False(t, migrated)

	assertFileStateEqual(t, "go.mod", modBefore)
	assertFileStateEqual(t, "go.sum", sumBefore)
	assertFileStateEqual(t, "main.go", mainBefore)

	require.NoError(t, executeBump(t, "v0.2.0"))
	assertBumpedToV020(t)
	assertFileStateEqual(t, "main.go", mainBefore)
}

// TestBumpMoved_frameworkAndV2Submodule verifies moved framework + /v2 submodule rewrite, go.mod cleanup, and build.
//
//nolint:paralleltest // Mutates environment and process working directory.
func TestBumpMoved_frameworkAndV2Submodule(t *testing.T) {
	requireGoTool(t)
	proxyURL := setupMovedBumpProxy(t)
	consumerDir := setupMovedV2Consumer(t)
	configureBumpEnv(t, proxyURL, consumerDir)

	temp := isolateRecoveryTemp(t)
	stdout, err := executeMovedBumpCaptured(t, "0.2.0")
	require.NoError(t, err)
	require.Empty(t, recoveryDirs(t, temp))
	require.Equal(t, 1, strings.Count(stdout, "Running: go get "))
	require.Contains(
		t,
		stdout,
		"Running: go get github.com/plurano/golusoris@v0.2.0 github.com/plurano/golusoris/submod/v2@latest\n",
	)
	require.Contains(t, stdout, "Rewrote moved imports in 2 file(s).\n")

	assertMigratedV2Consumer(t)
}

// TestBumpMoved_neighborOwnerAndStringLiteralUntouched verifies github.com/golusorisx/a and string literals survive.
//
//nolint:paralleltest // Mutates environment and process working directory.
func TestBumpMoved_neighborOwnerAndStringLiteralUntouched(t *testing.T) {
	requireGoTool(t)
	proxyURL := setupMovedBumpProxy(t)
	consumerDir := filepath.Join(t.TempDir(), "consumer")
	writeConsumerFile(t, consumerDir, "go.mod", strings.Join([]string{
		"module example.com/consumer",
		"",
		"go 1.22",
		"",
		"require (",
		"\tgithub.com/golusoris/golusoris v0.1.0",
		"\tgithub.com/golusorisx/a v0.1.0",
		")",
		"",
	}, "\n"), 0o600)
	writeConsumerFile(t, consumerDir, "main.go", strings.Join([]string{
		"package main",
		"",
		"import (",
		"\t\"fmt\"",
		"",
		"\t\"github.com/golusoris/golusoris\"",
		"\t\"github.com/golusorisx/a\"",
		")",
		"",
		"const oldLiteral = \"github.com/golusoris/golusoris/core\"",
		"",
		"func main() {",
		"\tfmt.Println(golusoris.Version, a.Value, oldLiteral)",
		"}",
		"",
	}, "\n"), 0o600)
	writeConsumerFile(t, consumerDir, "only_neighbor.go", strings.Join([]string{
		"package main",
		"",
		"import \"github.com/golusorisx/a\"",
		"",
		"var neighborMarker = a.Value + \"github.com/golusoris/golusoris\"",
		"",
	}, "\n"), 0o600)
	configureBumpEnv(t, proxyURL, consumerDir)
	neighborBefore := readFileState(t, "only_neighbor.go")

	stdout, err := executeMovedBumpCaptured(t, "v0.2.0")
	require.NoError(t, err)
	require.Contains(t, stdout, "Rewrote moved imports in 1 file(s).\n")
	assertFileStateEqual(t, "only_neighbor.go", neighborBefore)
	assertNeighborAndLiteralPreserved(t)
}

// TestBumpMoved_nestedModuleUntouched verifies files below a directory with its own go.mod stay untouched.
//
//nolint:paralleltest // Mutates environment and process working directory.
func TestBumpMoved_nestedModuleUntouched(t *testing.T) {
	requireGoTool(t)
	proxyURL := setupMovedBumpProxy(t)
	consumerDir := setupConsumerModule(t, "")
	writeConsumerFile(t, consumerDir, "nested/go.mod", strings.Join([]string{
		"module example.com/consumer/nested",
		"",
		"go 1.22",
		"",
		"require github.com/golusoris/golusoris v0.1.0",
		"",
	}, "\n"), 0o600)
	writeConsumerFile(t, consumerDir, "nested/nested.go", strings.Join([]string{
		"package nested",
		"",
		"import \"github.com/golusoris/golusoris\"",
		"",
		"var V = golusoris.Version",
		"",
	}, "\n"), 0o600)
	writeConsumerFile(t, consumerDir, "nested/sub/deep.go", strings.Join([]string{
		"package sub",
		"",
		"import \"github.com/golusoris/golusoris\"",
		"",
		"var Deep = golusoris.Version",
		"",
	}, "\n"), 0o600)
	writeConsumerFile(t, consumerDir, "nested/nested_test.go", strings.Join([]string{
		"package nested",
		"",
		"import (",
		"\t\"testing\"",
		"",
		"\t\"github.com/golusoris/golusoris\"",
		")",
		"",
		"func TestNested(t *testing.T) { _ = golusoris.Version }",
		"",
	}, "\n"), 0o600)
	configureBumpEnv(t, proxyURL, consumerDir)

	nestedModBefore := readFileState(t, "nested/go.mod")
	nestedGoBefore := readFileState(t, "nested/nested.go")
	deepGoBefore := readFileState(t, "nested/sub/deep.go")
	nestedTestBefore := readFileState(t, "nested/nested_test.go")

	stdout, err := executeMovedBumpCaptured(t, "v0.2.0")
	require.NoError(t, err)
	require.Contains(t, stdout, "Rewrote moved imports in 1 file(s).\n")

	assertFileStateEqual(t, "nested/go.mod", nestedModBefore)
	assertFileStateEqual(t, "nested/nested.go", nestedGoBefore)
	assertFileStateEqual(t, "nested/sub/deep.go", deepGoBefore)
	assertFileStateEqual(t, "nested/nested_test.go", nestedTestBefore)
}

type refusedGoFlagsCase struct {
	name      string
	flags     string
	want      string
	persisted bool
}

// TestBumpMoved_redirectedFilesRejected verifies Go only reads its flags before a refusal.
func TestBumpMoved_redirectedFilesRejected(t *testing.T) {
	requireGoTool(t)
	for _, tc := range refusedMigrationGoFlagCases() {
		t.Run(tc.name, func(t *testing.T) {
			dir := setupConsumerModule(t, "")
			configureBumpEnv(t, "off", dir)
			goenvPath, goenvBefore := configureRefusedGoFlags(t, tc.flags, tc.persisted)
			installGoHelperShim(t, "pass-through")
			t.Setenv("GOLUSORIS_TEST_GO_LOG", filepath.Join(dir, "calls.log"))
			assertRefusedMigrationBump(t, dir, tc.flags, tc.want, goenvPath, goenvBefore)
		})
	}
}

// refusedMigrationGoFlagCases lists refused GOFLAGS inputs across environment and `go env -w` defaults.
func refusedMigrationGoFlagCases() []refusedGoFlagsCase {
	return []refusedGoFlagsCase{
		{name: "environment", flags: "-modfile=alt.mod", want: "-modfile"},
		{name: "go env default", flags: "--modfile=alt.mod", want: "-modfile", persisted: true},
		{name: "quoted", flags: `-mod=mod "--modfile=alternate file.mod"`, want: "-modfile"},
		{name: "adjacent", flags: `'-mod=mod''-modfile=alt.mod'`, want: "-modfile"},
		{name: "overlay", flags: "-overlay=overlay.json", want: "-overlay"},
		{name: "overlay go env default", flags: "--overlay=overlay.json", want: "-overlay", persisted: true},
		{name: "json and modfile env", flags: "-json -modfile=alt.mod", want: "-json"},
		{name: "json and modfile go env default", flags: "-json -modfile=alt.mod", want: "-json", persisted: true},
		{name: "modfile and changed env", flags: "-modfile=alt.mod -changed", want: "-modfile"},
		{name: "modfile and changed go env default", flags: "-modfile=alt.mod -changed", want: "-modfile", persisted: true},
		{name: "json and overlay env", flags: "-json -overlay=overlay.json", want: "-json"},
		{name: "json and overlay go env default", flags: "-json -overlay=overlay.json", want: "-json", persisted: true},
		{name: "overlay and changed env", flags: "-overlay=overlay.json -changed", want: "-overlay"},
		{name: "overlay and changed go env default", flags: "-overlay=overlay.json -changed", want: "-overlay", persisted: true},
		{name: "json env", flags: "-json", want: "-json"},
		{name: "json go env default", flags: "-json", want: "-json", persisted: true},
		{name: "double-dash json env", flags: "--json", want: "-json"},
		{name: "double-dash json go env default", flags: "--json", want: "-json", persisted: true},
		{name: "changed env", flags: "-changed", want: "-changed"},
		{name: "changed go env default", flags: "-changed", want: "-changed", persisted: true},
		{name: "u env", flags: "-u", want: "-u"},
		{name: "u go env default", flags: "-u", want: "-u", persisted: true},
		{name: "dry-run n", flags: "-n", want: "-n"},
		{name: "tidy diff", flags: "-diff", want: "-diff"},
		{name: "edit print", flags: "-print", want: "-print"},
		{name: "unfinished double quote", flags: `"-mod=mod`, want: "GOFLAGS"},
		{name: "unfinished single quote go env default", flags: `'-mod=mod`, want: "GOFLAGS", persisted: true},
		{name: "non-flag entry", flags: "positional", want: "GOFLAGS"},
	}
}

// configureRefusedGoFlags sets GOFLAGS in the environment or persists it via `go env -w` in an isolated GOENV file.
func configureRefusedGoFlags(t *testing.T, flags string, persisted bool) (string, recordedFileState) {
	t.Helper()
	if !persisted {
		t.Setenv("GOFLAGS", flags)
		return "", recordedFileState{}
	}
	goenvPath := filepath.Join(t.TempDir(), "goenv")
	t.Setenv("GOENV", goenvPath)
	t.Setenv("GOFLAGS", "")
	out, err := runGoCommand(t.Context(), newBumpRunner(t), "env", "-w", "GOFLAGS="+flags)
	require.NoError(t, err, out)
	return goenvPath, readFileState(t, goenvPath)
}

// assertRefusedMigrationBump runs moved bump and verifies refusal without file edits, recovery dirs, or GOENV loss.
func assertRefusedMigrationBump(
	t *testing.T,
	dir, flags, want, goenvPath string,
	goenvBefore recordedFileState,
) {
	t.Helper()
	writeConsumerFile(t, dir, "alt.mod", string(readFileState(t, "go.mod").data), 0o600)
	for _, name := range []string{"go.sum", "alt.sum"} {
		writeConsumerFile(t, dir, name, "", 0o600)
	}
	before := make(map[string]recordedFileState, 5)
	for _, name := range []string{"go.mod", "go.sum", "alt.mod", "alt.sum", "main.go"} {
		before[name] = readFileState(t, name)
	}
	temp := isolateRecoveryTemp(t)
	_, err := executeMovedBumpCaptured(t, "v0.2.0")
	require.ErrorIs(t, err, errUnsafeGoFlags)
	require.ErrorContains(t, err, "unset "+want+" and run again")
	require.Equal(
		t,
		"env -json=true -changed=false -u=false -w=false GOFLAGS\n",
		string(readFileState(t, "calls.log").data),
	)
	require.Empty(t, recoveryDirs(t, temp))
	for name, state := range before {
		assertFileStateEqual(t, name, state)
	}
	if goenvPath != "" {
		assertPersistedGoFlagsIntact(t, goenvPath, goenvBefore, flags)
	}
}

// assertPersistedGoFlagsIntact verifies a value saved by `go env -w` still stands on disk and through `go env`.
func assertPersistedGoFlagsIntact(t *testing.T, goenvPath string, wantState recordedFileState, wantFlags string) {
	t.Helper()
	assertFileStateEqual(t, goenvPath, wantState)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	out, err := exec.CommandContext(
		ctx,
		realGoPath(t),
		"env", "-json=true", "-changed=false", "-u=false", "-w=false", "GOFLAGS",
	).Output()
	require.NoError(t, err)
	var parsed map[string]string
	require.NoError(t, json.Unmarshal(out, &parsed))
	require.Equal(t, wantFlags, parsed["GOFLAGS"])
}

// TestBumpMoved_goEnvInvalidOutputRejected refuses undecodable or GOFLAGS-less `go env` stdout before any edit.
func TestBumpMoved_goEnvInvalidOutputRejected(t *testing.T) {
	requireGoTool(t)
	for _, tc := range []struct {
		name   string
		stdout string
	}{
		{name: "empty stdout", stdout: ""},
		{name: "non-json text", stdout: "[WARN] shim stdout\n"},
		{name: "truncated json", stdout: "{\"GOFLAGS\":\n"},
		{name: "json array", stdout: "[]\n"},
		{name: "json null", stdout: "null\n"},
		{name: "missing GOFLAGS key", stdout: "{\"GOPATH\":\"/tmp\"}\n"},
		{name: "wrong case key", stdout: "{\"goflags\":\"\"}\n"},
		{name: "null GOFLAGS value", stdout: "{\"GOFLAGS\":null}\n"},
		{name: "numeric GOFLAGS value", stdout: "{\"GOFLAGS\":1}\n"},
		{name: "trailing noise", stdout: "{\"GOFLAGS\":\"\"}\n[WARN] trailing\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := setupConsumerModule(t, "")
			configureBumpEnv(t, "off", dir)
			writeConsumerFile(t, dir, "go.sum", "", 0o600)
			modBefore := readFileState(t, "go.mod")
			sumBefore := readFileState(t, "go.sum")
			mainBefore := readFileState(t, "main.go")
			installGoHelperShim(t, "env-stdout")
			t.Setenv("GOLUSORIS_TEST_ENV_STDOUT", tc.stdout)
			t.Setenv("GOLUSORIS_TEST_GO_LOG", filepath.Join(dir, "calls.log"))
			temp := isolateRecoveryTemp(t)

			_, err := executeMovedBumpCaptured(t, "v0.2.0")
			require.Error(t, err)
			require.ErrorContains(t, err, "decode go env json")
			require.Equal(
				t,
				"env -json=true -changed=false -u=false -w=false GOFLAGS\n",
				string(readFileState(t, "calls.log").data),
			)
			require.Empty(t, recoveryDirs(t, temp))
			assertFileStateEqual(t, "go.mod", modBefore)
			assertFileStateEqual(t, "go.sum", sumBefore)
			assertFileStateEqual(t, "main.go", mainBefore)
		})
	}
}

// TestBumpMoved_chdirGoFlagRejected verifies `-C` in GOFLAGS stops on the `go env` probe before any change.
func TestBumpMoved_chdirGoFlagRejected(t *testing.T) {
	requireGoTool(t)
	dir := setupConsumerModule(t, "")
	configureBumpEnv(t, "off", dir)
	writeConsumerFile(t, dir, "go.sum", "", 0o600)
	modBefore := readFileState(t, "go.mod")
	sumBefore := readFileState(t, "go.sum")
	mainBefore := readFileState(t, "main.go")
	t.Setenv("GOFLAGS", "-C=..")
	installGoHelperShim(t, "pass-through")
	t.Setenv("GOLUSORIS_TEST_GO_LOG", filepath.Join(dir, "calls.log"))
	temp := isolateRecoveryTemp(t)

	_, err := executeMovedBumpCaptured(t, "v0.2.0")
	require.Error(t, err)
	require.ErrorContains(t, err, "read GOFLAGS")
	require.Equal(
		t,
		"env -json=true -changed=false -u=false -w=false GOFLAGS\n",
		string(readFileState(t, "calls.log").data),
	)
	require.Empty(t, recoveryDirs(t, temp))
	assertFileStateEqual(t, "go.mod", modBefore)
	assertFileStateEqual(t, "go.sum", sumBefore)
	assertFileStateEqual(t, "main.go", mainBefore)
}

// TestBumpMoved_otherGoFlags accepts every allow-listed flag plus embedded flag text in a quoted value.
func TestBumpMoved_otherGoFlags(t *testing.T) {
	requireGoTool(t)
	seen := make(map[string]bool, len(allowedMigrationGoFlags))
	for _, tc := range allowListedMigrationGoFlagCases() {
		require.False(t, seen[tc.name], "duplicate allow-listed name %s", tc.name)
		require.Contains(t, allowedMigrationGoFlags, tc.name)
		seen[tc.name] = true
		t.Run("allow/"+tc.name, func(t *testing.T) {
			configureBumpEnv(t, "off", setupConsumerModule(t, ""))
			t.Setenv("GOFLAGS", tc.flag)
			require.NoError(t, checkMigrationGoFlags(t.Context(), newBumpRunner(t)))
		})
	}
	require.Len(t, seen, len(allowedMigrationGoFlags))
	for _, flags := range []string{"-mod=mod", "-tags=use-modfile", `"-ldflags=-s -modfile=alt.mod"`, `"-ldflags=-s -overlay=overlay.json"`} {
		t.Run(flags, func(t *testing.T) {
			configureBumpEnv(t, "off", setupConsumerModule(t, ""))
			t.Setenv("GOFLAGS", flags)
			require.NoError(t, checkMigrationGoFlags(t.Context(), newBumpRunner(t)))
		})
	}
}

// TestBumpMoved_unsafeGoFlagParsing verifies quote splitting, allow-list membership, and refusal normalization.
func TestBumpMoved_unsafeGoFlagParsing(t *testing.T) {
	t.Parallel()
	for _, tc := range allowListedMigrationGoFlagCases() {
		require.Empty(t, unsafeGoFlag("-"+tc.name+"=val"))
		require.Empty(t, unsafeGoFlag("--"+tc.name))
	}
	for _, tc := range []struct {
		flags string
		want  string
	}{
		{flags: "", want: ""},
		{flags: " \t\r\n ", want: ""},
		{flags: "-ldflags='-s", want: ""},
		{flags: "-C=..", want: "-C"},
		{flags: "--C=..", want: "-C"},
		{flags: "-json", want: "-json"},
		{flags: "--json=true", want: "-json"},
		{flags: "-changed", want: "-changed"},
		{flags: "-modfile=alt.mod", want: "-modfile"},
		{flags: "--overlay=o.json", want: "-overlay"},
		{flags: "-u=patch", want: "-u"},
		{flags: "-n", want: "-n"},
		{flags: "-diff", want: "-diff"},
		{flags: "-print", want: "-print"},
		{flags: `-ldflags="-s -w"`, want: `-w"`},
		{flags: `"-mod=mod`, want: "GOFLAGS"},
		{flags: `'-mod=mod`, want: "GOFLAGS"},
		{flags: `-mod=mod "-v`, want: "GOFLAGS"},
		{flags: `'-mod=mod'"-v`, want: "GOFLAGS"},
		{flags: `""`, want: "GOFLAGS"},
		{flags: "-", want: "GOFLAGS"},
		{flags: "--", want: "GOFLAGS"},
		{flags: "---mod=mod", want: "GOFLAGS"},
		{flags: "-=1", want: "GOFLAGS"},
		{flags: "--=1", want: "GOFLAGS"},
		{flags: "positional", want: "GOFLAGS"},
	} {
		require.Equal(t, tc.want, unsafeGoFlag(tc.flags), "flags=%q", tc.flags)
	}
}

// allowListedMigrationGoFlagCases lists every allow-listed GOFLAGS name once with a valid sample flag.
func allowListedMigrationGoFlagCases() []struct {
	name string
	flag string
} {
	return []struct {
		name string
		flag string
	}{
		{name: "a", flag: "-a"},
		{name: "asan", flag: "--asan"},
		{name: "asmflags", flag: "-asmflags="},
		{name: "buildmode", flag: "-buildmode=default"},
		{name: "buildvcs", flag: "--buildvcs=auto"},
		{name: "compiler", flag: "-compiler=gc"},
		{name: "count", flag: "-count=1"},
		{name: "cover", flag: "-cover"},
		{name: "covermode", flag: "-covermode=set"},
		{name: "coverpkg", flag: "-coverpkg=./..."},
		{name: "failfast", flag: "--failfast"},
		{name: "gccgoflags", flag: "-gccgoflags="},
		{name: "gcflags", flag: "-gcflags="},
		{name: "installsuffix", flag: "-installsuffix=sfx"},
		{name: "ldflags", flag: "-ldflags=-s"},
		{name: "linkshared", flag: "-linkshared"},
		{name: "mod", flag: "--mod=mod"},
		{name: "modcacherw", flag: "-modcacherw"},
		{name: "msan", flag: "-msan"},
		{name: "p", flag: "-p=2"},
		{name: "parallel", flag: "-parallel=2"},
		{name: "pgo", flag: "-pgo=off"},
		{name: "race", flag: "--race"},
		{name: "short", flag: "-short"},
		{name: "shuffle", flag: "-shuffle=off"},
		{name: "tags", flag: "--tags=unit"},
		{name: "timeout", flag: "-timeout=1m"},
		{name: "toolexec", flag: "-toolexec="},
		{name: "trimpath", flag: "--trimpath"},
		{name: "v", flag: "-v"},
		{name: "vet", flag: "-vet=off"},
		{name: "work", flag: "-work"},
		{name: "x", flag: "--x"},
	}
}

// TestBumpMoved_replaceDirectiveRejected verifies a moved left-side replace directive stops before any change.
//
//nolint:paralleltest // Mutates environment and process working directory.
func TestBumpMoved_replaceDirectiveRejected(t *testing.T) {
	requireGoTool(t)
	proxyURL := setupMovedBumpProxy(t)
	consumerDir := filepath.Join(t.TempDir(), "consumer")
	writeConsumerFile(t, consumerDir, "go.mod", strings.Join([]string{
		"module example.com/consumer",
		"",
		"go 1.22",
		"",
		"require github.com/golusoris/golusoris v0.1.0",
		"",
		"replace github.com/golusoris/golusoris => ../local-fork",
		"",
	}, "\n"), 0o640)
	writeConsumerFile(t, consumerDir, "main.go", strings.Join([]string{
		"package main",
		"",
		"import \"github.com/golusoris/golusoris\"",
		"",
		"func main() { println(golusoris.Version) }",
		"",
	}, "\n"), 0o640)
	configureBumpEnv(t, proxyURL, consumerDir)

	modBefore := readFileState(t, "go.mod")
	mainBefore := readFileState(t, "main.go")

	_, err := executeMovedBumpCaptured(t, "v0.2.0")
	require.Error(t, err)
	require.ErrorContains(t, err, "replace github.com/golusoris/golusoris => ../local-fork")
	require.ErrorContains(t, err, "by hand")

	assertFileStateEqual(t, "go.mod", modBefore)
	assertFileStateEqual(t, "main.go", mainBefore)
	require.NoFileExists(t, "go.sum")
}

// TestBumpMoved_missingVersionRestoresAll verifies rollback restores files and permissions and keeps absent go.sum absent.
//
//nolint:paralleltest // Mutates environment and process working directory.
func TestBumpMoved_missingVersionRestoresAll(t *testing.T) {
	requireGoTool(t)
	proxyURL := setupMovedBumpProxy(t)
	consumerDir := setupMovedV2Consumer(t)
	configureBumpEnv(t, proxyURL, consumerDir)

	modBefore := readFileState(t, "go.mod")
	mainBefore := readFileState(t, "main.go")
	testBefore := readFileState(t, "main_test.go")
	require.NoFileExists(t, "go.sum")

	temp := isolateRecoveryTemp(t)
	_, err := executeMovedBumpCaptured(t, "v0.9.9")
	require.Error(t, err)
	require.ErrorContains(t, err, "go get github.com/plurano/golusoris@v0.9.9")
	assertInterruptedRecovery(t, temp, err, modBefore, mainBefore, testBefore)

	assertFileStateEqual(t, "go.mod", modBefore)
	assertFileStateEqual(t, "main.go", mainBefore)
	assertFileStateEqual(t, "main_test.go", testBefore)
	require.NoFileExists(t, "go.sum")
}

// TestBumpMoved_tidyFailureRemovesCreatedGoSum verifies go.sum created by go get is removed if go mod tidy fails.
//
//nolint:paralleltest // Mutates environment and process working directory.
func TestBumpMoved_tidyFailureRemovesCreatedGoSum(t *testing.T) {
	requireGoTool(t)
	proxyURL := setupMovedBumpProxy(t)
	consumerDir := setupConsumerModule(t, "github.com/golusoris/golusoris/missing")
	require.NoError(t, os.Chmod(filepath.Join(consumerDir, "go.mod"), 0o640))
	require.NoError(t, os.Chmod(filepath.Join(consumerDir, "main.go"), 0o640))
	configureBumpEnv(t, proxyURL, consumerDir)

	modBefore := readFileState(t, "go.mod")
	mainBefore := readFileState(t, "main.go")
	require.NoFileExists(t, "go.sum")

	temp := isolateRecoveryTemp(t)
	_, err := executeMovedBumpCaptured(t, "v0.2.0")
	require.Error(t, err)
	require.ErrorContains(t, err, "go mod tidy")
	assertInterruptedRecovery(t, temp, err, modBefore, mainBefore)

	assertFileStateEqual(t, "go.mod", modBefore)
	assertFileStateEqual(t, "main.go", mainBefore)
	require.NoFileExists(t, "go.sum")
}

// TestBumpMoved_tidyFailureRestoresExistingGoSum verifies an existing go.sum and its permissions are restored on failure.
//
//nolint:paralleltest // Mutates environment and process working directory.
func TestBumpMoved_tidyFailureRestoresExistingGoSum(t *testing.T) {
	requireGoTool(t)
	proxyURL := setupMovedBumpProxy(t)
	consumerDir := setupConsumerModule(t, "github.com/golusoris/golusoris/missing")
	writeConsumerFile(t, consumerDir, "go.sum", "github.com/golusoris/golusoris v0.1.0 h1:original=\n", 0o640)
	require.NoError(t, os.Chmod(filepath.Join(consumerDir, "go.mod"), 0o640))
	configureBumpEnv(t, proxyURL, consumerDir)

	modBefore := readFileState(t, "go.mod")
	sumBefore := readFileState(t, "go.sum")
	mainBefore := readFileState(t, "main.go")

	_, err := executeMovedBumpCaptured(t, "v0.2.0")
	require.Error(t, err)
	require.ErrorContains(t, err, "go mod tidy")

	assertFileStateEqual(t, "go.mod", modBefore)
	assertFileStateEqual(t, "go.sum", sumBefore)
	assertFileStateEqual(t, "main.go", mainBefore)
}

// TestBumpMoved_noMovedRequirementsNoOp verifies migrateMovedModule returns false without edits when already migrated.
func TestBumpMoved_noMovedRequirementsNoOp(t *testing.T) {
	requireGoTool(t)
	proxyURL := setupMovedBumpProxy(t)
	consumerDir := filepath.Join(t.TempDir(), "consumer")
	writeConsumerFile(t, consumerDir, "go.mod", strings.Join([]string{
		"module example.com/consumer",
		"",
		"go 1.22",
		"",
		"require github.com/plurano/golusoris v0.2.0",
		"",
	}, "\n"), 0o640)
	writeConsumerFile(t, consumerDir, "main.go", strings.Join([]string{
		"package main",
		"",
		"import \"github.com/plurano/golusoris\"",
		"",
		"func main() { println(golusoris.Version) }",
		"",
	}, "\n"), 0o640)
	configureBumpEnv(t, proxyURL, consumerDir)
	t.Setenv("GOFLAGS", "-modfile=alt.mod")

	modBefore := readFileState(t, "go.mod")
	mainBefore := readFileState(t, "main.go")

	ctx, cancel := context.WithTimeout(t.Context(), movedTestTimeout)
	defer cancel()
	migrated, err := migrateMovedModule(ctx, newBumpRunner(t), movedFrameworkPath, "v0.2.0")
	require.NoError(t, err)
	require.False(t, migrated)
	assertFileStateEqual(t, "go.mod", modBefore)
	assertFileStateEqual(t, "main.go", mainBefore)
}

// TestRollbackMigration_joinsRestoreFailure guards against losing the step error when rollback also fails.
func TestRollbackMigration_joinsRestoreFailure(t *testing.T) {
	t.Parallel()
	blockingDir := filepath.Join(t.TempDir(), "occupied")
	require.NoError(t, os.MkdirAll(filepath.Join(blockingDir, "child"), 0o750))

	stepErr := fmt.Errorf("scaffold: simulated step failure: %w", context.DeadlineExceeded)
	recovery := migrationRecovery{
		dir: t.TempDir(), goStarted: true, snapshots: []fileSnapshot{{path: blockingDir, existed: false}},
	}
	joined := recovery.finish(stepErr, io.Discard)
	require.DirExists(t, recovery.dir)
	require.Error(t, joined)
	require.ErrorIs(t, joined, stepErr)
	require.ErrorIs(t, joined, context.DeadlineExceeded)
	require.ErrorContains(t, joined, "a go process may still be running")
	require.ErrorContains(t, joined, "scaffold: remove")
	require.ErrorContains(t, joined, recovery.dir)
}

// setupMovedBumpProxy creates a file-based proxy containing legacy, moved, v2 submodule, and neighbor modules.
func setupMovedBumpProxy(t *testing.T) string {
	t.Helper()
	_, proxyURL := setupMovedBumpProxyWithDir(t)
	return proxyURL
}

// setupMovedBumpProxyWithDir creates the moved-module file proxy and returns both its root directory and file:// URL.
func setupMovedBumpProxyWithDir(t *testing.T) (string, string) {
	t.Helper()
	proxyDir, proxyURL := newFileProxyDir(t)
	publishProxyModule(
		t,
		proxyDir,
		legacyFrameworkPath,
		proxyModuleRelease{
			version: "v0.1.0",
			files:   map[string]string{"golusoris.go": "package golusoris\n\nconst Version = \"v0.1.0\"\n"},
		},
		proxyModuleRelease{
			version: "v0.2.0",
			files:   map[string]string{"golusoris.go": "package golusoris\n\nconst Version = \"v0.2.0\"\n"},
		},
	)
	publishProxyModule(
		t,
		proxyDir,
		movedFrameworkPath,
		proxyModuleRelease{
			version: "v0.2.0",
			files:   map[string]string{"golusoris.go": "package golusoris\n\nconst Version = \"v0.2.0\"\n"},
		},
	)
	publishProxyModule(
		t,
		proxyDir,
		"github.com/plurano/golusoris/submod/v2",
		proxyModuleRelease{
			version: "v2.1.0",
			files: map[string]string{
				"subpkg/subpkg.go": "package subpkg\n\nconst Label = \"v2.1.0\"\n",
				"blank/blank.go":   "package blank\n\nconst Loaded = true\n",
			},
		},
	)
	publishProxyModule(
		t,
		proxyDir,
		"github.com/golusorisx/a",
		proxyModuleRelease{
			version: "v0.1.0",
			files:   map[string]string{"a.go": "package a\n\nconst Value = \"neighbor\"\n"},
		},
	)
	return proxyDir, proxyURL
}

// setupMovedV2Consumer creates a consumer module with direct, v2 submodule, indirect moved deps, and a _test.go file.
func setupMovedV2Consumer(t *testing.T) string {
	t.Helper()
	consumerDir := filepath.Join(t.TempDir(), "consumer")
	writeConsumerFile(t, consumerDir, "go.mod", strings.Join([]string{
		"// custom header comment preserved on rollback",
		"module example.com/consumer",
		"",
		"go 1.22",
		"",
		"require (",
		"\tgithub.com/golusoris/golusoris v0.1.0",
		"\tgithub.com/golusoris/golusoris/submod/v2 v2.0.0",
		"\tgithub.com/golusoris/golusoris/retiredindirect v0.1.0 // indirect",
		")",
		"",
	}, "\n"), 0o640)
	writeConsumerFile(t, consumerDir, "main.go", strings.Join([]string{
		"package main",
		"",
		"import (",
		"\t\"fmt\"",
		"",
		"\t\"github.com/golusoris/golusoris\"",
		"\tsubalias \"github.com/golusoris/golusoris/submod/v2/subpkg\"",
		"\t_ \"github.com/golusoris/golusoris/submod/v2/blank\"",
		")",
		"",
		"func main() {",
		"\tfmt.Println(golusoris.Version, subalias.Label)",
		"}",
		"",
	}, "\n"), 0o640)
	writeConsumerFile(t, consumerDir, "main_test.go", strings.Join([]string{
		"package main",
		"",
		"import (",
		"\t\"testing\"",
		"",
		"\t\"github.com/golusoris/golusoris\"",
		"\ttestsub \"github.com/golusoris/golusoris/submod/v2/subpkg\"",
		")",
		"",
		"func TestConsumerMovedImports(t *testing.T) {",
		"\tif golusoris.Version != \"v0.2.0\" || testsub.Label != \"v2.1.0\" {",
		"\t\tt.Fatalf(\"unexpected versions: %s %s\", golusoris.Version, testsub.Label)",
		"\t}",
		"}",
		"",
	}, "\n"), 0o600)
	return consumerDir
}

// assertMigratedV2Consumer verifies rewritten imports, clean go.mod, go build, and go test after migration.
func assertMigratedV2Consumer(t *testing.T) {
	t.Helper()
	mainSrc, err := os.ReadFile("main.go")
	require.NoError(t, err)
	mainStr := string(mainSrc)
	require.Contains(t, mainStr, `"github.com/plurano/golusoris"`)
	require.Contains(t, mainStr, `subalias "github.com/plurano/golusoris/submod/v2/subpkg"`)
	require.Contains(t, mainStr, `_ "github.com/plurano/golusoris/submod/v2/blank"`)
	require.NotContains(t, mainStr, "github.com/golusoris")

	testSrc, readTestErr := os.ReadFile("main_test.go")
	require.NoError(t, readTestErr)
	testStr := string(testSrc)
	require.Contains(t, testStr, `"github.com/plurano/golusoris"`)
	require.Contains(t, testStr, `testsub "github.com/plurano/golusoris/submod/v2/subpkg"`)
	require.NotContains(t, testStr, "github.com/golusoris")

	modSrc, readModErr := os.ReadFile("go.mod")
	require.NoError(t, readModErr)
	modStr := string(modSrc)
	require.Contains(t, modStr, "github.com/plurano/golusoris v0.2.0")
	require.Contains(t, modStr, "github.com/plurano/golusoris/submod/v2 v2.1.0")
	require.NotContains(t, modStr, "github.com/golusoris")

	ctx, cancel := context.WithTimeout(t.Context(), movedTestTimeout)
	defer cancel()
	buildOut, buildErr := runGoCommand(ctx, newBumpRunner(t), "build", "./...")
	require.NoError(t, buildErr, buildOut)
	testOut, testErr := runGoCommand(ctx, newBumpRunner(t), "test", "./...")
	require.NoError(t, testErr, testOut)
}

// assertNeighborAndLiteralPreserved checks untouched neighbor owner import, string literal, go.mod, and build.
func assertNeighborAndLiteralPreserved(t *testing.T) {
	t.Helper()
	mainSrc, err := os.ReadFile("main.go")
	require.NoError(t, err)
	mainStr := string(mainSrc)
	require.Contains(t, mainStr, `"github.com/plurano/golusoris"`)
	require.Contains(t, mainStr, `"github.com/golusorisx/a"`)
	require.Contains(t, mainStr, `const oldLiteral = "github.com/golusoris/golusoris/core"`)

	modSrc, readModErr := os.ReadFile("go.mod")
	require.NoError(t, readModErr)
	modStr := string(modSrc)
	require.Contains(t, modStr, "github.com/plurano/golusoris v0.2.0")
	require.Contains(t, modStr, "github.com/golusorisx/a v0.1.0")
	require.NotContains(t, modStr, "github.com/golusoris/")

	ctx, cancel := context.WithTimeout(t.Context(), movedTestTimeout)
	defer cancel()
	buildOut, buildErr := runGoCommand(ctx, newBumpRunner(t), "build", "./...")
	require.NoError(t, buildErr, buildOut)
}

// executeMovedBumpCaptured runs bumpFramework for movedFrameworkPath@version while capturing process stdout.
func executeMovedBumpCaptured(t *testing.T, version string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), movedTestTimeout)
	defer cancel()

	origStdout := os.Stdout
	reader, writer, pipeErr := os.Pipe()
	require.NoError(t, pipeErr)
	os.Stdout = writer

	runErr := bumpFramework(ctx, movedFrameworkPath, version)
	require.NoError(t, writer.Close())
	os.Stdout = origStdout

	captured, readErr := io.ReadAll(reader)
	require.NoError(t, readErr)
	require.NoError(t, reader.Close())
	return string(captured), runErr
}

// writeConsumerFile creates parent directories and writes relPath inside root with exact permission bits.
func writeConsumerFile(t *testing.T, root, relPath, content string, perm fs.FileMode) {
	t.Helper()
	fullPath := filepath.Join(root, filepath.FromSlash(relPath))
	require.NoError(t, os.MkdirAll(filepath.Dir(fullPath), 0o750))
	require.NoError(t, os.WriteFile(fullPath, []byte(content), perm))
	require.NoError(t, os.Chmod(fullPath, perm))
}

// readFileState reads path's exact bytes and permission mode for byte-for-byte comparison.
func readFileState(t *testing.T, path string) recordedFileState {
	t.Helper()
	info, err := os.Stat(path)
	require.NoError(t, err)
	data, readErr := os.ReadFile(path)
	require.NoError(t, readErr)
	return recordedFileState{
		data: data,
		perm: info.Mode().Perm(),
	}
}

// assertFileStateEqual asserts path still matches want bytes and permission bits.
func assertFileStateEqual(t *testing.T, path string, want recordedFileState) {
	t.Helper()
	got := readFileState(t, path)
	require.Equal(t, want.data, got.data, "content mismatch for %s", path)
	require.Equal(t, want.perm, got.perm, "permission mismatch for %s", path)
}

// TestBumpMoved_toolDirectiveMoves verifies a tool directive on a moved module leaves no old path in go.mod.
//
//nolint:paralleltest // Mutates environment and process working directory.
func TestBumpMoved_toolDirectiveMoves(t *testing.T) {
	requireGoTool(t)
	proxyURL := setupMovedBumpProxy(t)
	consumerDir := setupConsumerModule(t, "")
	writeConsumerFile(t, consumerDir, "go.mod", strings.Join([]string{
		"module example.com/consumer",
		"",
		"go 1.24",
		"",
		"tool github.com/golusoris/golusoris",
		"",
		"require github.com/golusoris/golusoris v0.1.0",
		"",
	}, "\n"), 0o600)
	configureBumpEnv(t, proxyURL, consumerDir)

	_, err := executeMovedBumpCaptured(t, "v0.2.0")
	require.NoError(t, err)
	modAfter := string(readFileState(t, "go.mod").data)
	require.Contains(t, modAfter, "tool github.com/plurano/golusoris\n")
	require.NotContains(t, modAfter, "github.com/golusoris/")
}

// TestInspectGoMod_largeModuleFile verifies a go.mod whose JSON exceeds the diagnostics cap is still read in full.
//
//nolint:paralleltest // Mutates environment and process working directory.
func TestInspectGoMod_largeModuleFile(t *testing.T) {
	requireGoTool(t)
	consumerDir := t.TempDir()
	var mod strings.Builder
	mod.WriteString("module example.com/consumer\n\ngo 1.22\n\nrequire (\n")
	for i := range 1500 {
		fmt.Fprintf(&mod, "\texample.com/dependency/number%04d v1.0.0\n", i)
	}
	mod.WriteString(")\n\nreplace github.com/golusoris/golusoris => ../local-fork\n")
	writeConsumerFile(t, consumerDir, "go.mod", mod.String(), 0o600)
	configureBumpEnv(t, "off", consumerDir)

	ctx, cancel := context.WithTimeout(t.Context(), movedTestTimeout)
	defer cancel()
	directives, err := inspectGoMod(ctx, newBumpRunner(t))
	require.NoError(t, err)
	require.ErrorIs(t, checkMovedReplaces(directives), errManualReplace)
}

// TestBumpMoved_appBelowOldOwnerPreservesOwnImports verifies an app under github.com/golusoris keeps its own imports.
//
//nolint:paralleltest // Mutates environment and process working directory.
func TestBumpMoved_appBelowOldOwnerPreservesOwnImports(t *testing.T) {
	requireGoTool(t)
	verifyAppBelowOldOwnerPreservesOwnImports(t, false)
	verifyAppBelowOldOwnerPreservesOwnImports(t, true)
}

// verifyAppBelowOldOwnerPreservesOwnImports runs the old-owner app bump with or without github.com/plurano/app in proxy.
func verifyAppBelowOldOwnerPreservesOwnImports(t *testing.T, publishNewOwnerApp bool) {
	t.Helper()
	proxyDir, proxyURL := setupMovedBumpProxyWithDir(t)
	if publishNewOwnerApp {
		publishProxyModule(t, proxyDir, "github.com/plurano/app", proxyModuleRelease{
			version: "v0.1.0",
			files:   map[string]string{"in/in.go": "package in\n\nconst Origin = \"downloaded-proxy\"\n"},
		})
	}
	consumerDir := setupOldOwnerAppConsumer(t)
	configureBumpEnv(t, proxyURL, consumerDir)
	inBefore := readFileState(t, "in/in.go")

	stdout, err := executeMovedBumpCaptured(t, "v0.2.0")
	require.NoError(t, err)
	require.Contains(t, stdout, "Rewrote moved imports in 1 file(s).\n")
	require.Contains(t, stdout, untouchedMigrationNotice+"\n")
	require.Equal(t, 1, strings.Count(stdout, untouchedMigrationNotice))
	assertFileStateEqual(t, "in/in.go", inBefore)
	assertOldOwnerAppMigrated(t)
}

// setupOldOwnerAppConsumer writes an application whose own module path lies below the old owner.
func setupOldOwnerAppConsumer(t *testing.T) string {
	t.Helper()
	consumerDir := filepath.Join(t.TempDir(), "app")
	writeConsumerFile(t, consumerDir, "go.mod", strings.Join([]string{
		"module github.com/golusoris/app",
		"",
		"go 1.22",
		"",
		"require github.com/golusoris/golusoris v0.1.0",
		"",
	}, "\n"), 0o640)
	writeConsumerFile(t, consumerDir, "in/in.go", "package in\n\nconst Origin = \"local-worktree\"\n", 0o640)
	writeConsumerFile(t, consumerDir, "main.go", strings.Join([]string{
		"package main",
		"",
		"import (",
		"\t\"fmt\"",
		"",
		"\t\"github.com/golusoris/app/in\"",
		"\t\"github.com/golusoris/golusoris\"",
		")",
		"",
		"func main() { fmt.Println(in.Origin, golusoris.Version) }",
		"",
	}, "\n"), 0o640)
	writeConsumerFile(t, consumerDir, "main_test.go", strings.Join([]string{
		"package main",
		"",
		"import (",
		"\t\"testing\"",
		"",
		"\t\"github.com/golusoris/app/in\"",
		")",
		"",
		"func TestLocalPackageUsed(t *testing.T) {",
		"\tif in.Origin != \"local-worktree\" {",
		"\t\tt.Fatalf(\"got %q, want local-worktree\", in.Origin)",
		"\t}",
		"}",
		"",
	}, "\n"), 0o600)
	return consumerDir
}

// assertOldOwnerAppMigrated verifies framework import moved, own import stayed, and go.mod did not require new-owner app.
func assertOldOwnerAppMigrated(t *testing.T) {
	t.Helper()
	mainStr := string(readFileState(t, "main.go").data)
	require.Contains(t, mainStr, `"github.com/golusoris/app/in"`)
	require.Contains(t, mainStr, `"github.com/plurano/golusoris"`)
	require.NotContains(t, mainStr, "github.com/plurano/app")
	require.NotContains(t, mainStr, `"github.com/golusoris/golusoris"`)

	modStr := string(readFileState(t, "go.mod").data)
	require.Contains(t, modStr, "module github.com/golusoris/app\n")
	require.Contains(t, modStr, "github.com/plurano/golusoris v0.2.0")
	require.NotContains(t, modStr, "github.com/plurano/app")

	sumStr := string(readFileState(t, "go.sum").data)
	require.NotContains(t, sumStr, "github.com/plurano/app")

	ctx, cancel := context.WithTimeout(t.Context(), movedTestTimeout)
	defer cancel()
	testOut, testErr := runGoCommand(ctx, newBumpRunner(t), "test", "./...")
	require.NoError(t, testErr, testOut)
}

// TestBumpMoved_appBelowRequiredMovedModule verifies an app nested under a required moved module path keeps own imports.
//
//nolint:paralleltest // Mutates environment and process working directory.
func TestBumpMoved_appBelowRequiredMovedModule(t *testing.T) {
	requireGoTool(t)
	proxyDir, proxyURL := setupMovedBumpProxyWithDir(t)
	publishProxyModule(t, proxyDir, movedFrameworkPath, proxyModuleRelease{
		version: "v0.2.0",
		files: map[string]string{
			"golusoris.go":                   "package golusoris\n\nconst Version = \"v0.2.0\"\n",
			"examples/app/internal/in/in.go": "package in\n\nconst Origin = \"remote-framework\"\n",
		},
	})
	consumerDir := setupAppBelowMovedModuleConsumer(t)
	configureBumpEnv(t, proxyURL, consumerDir)

	stdout, err := executeMovedBumpCaptured(t, "v0.2.0")
	require.NoError(t, err)
	require.Contains(t, stdout, "Rewrote moved imports in 1 file(s).\n")
	assertAppBelowMovedModuleMigrated(t)
}

// setupAppBelowMovedModuleConsumer creates a module whose path lies below github.com/golusoris/golusoris.
func setupAppBelowMovedModuleConsumer(t *testing.T) string {
	t.Helper()
	consumerDir := filepath.Join(t.TempDir(), "subapp")
	writeConsumerFile(t, consumerDir, "go.mod", strings.Join([]string{
		"module github.com/golusoris/golusoris/examples/app",
		"",
		"go 1.24",
		"",
		"tool github.com/golusoris/golusoris/examples/app/cmd/gen",
		"",
		"require github.com/golusoris/golusoris v0.1.0",
		"",
	}, "\n"), 0o640)
	writeConsumerFile(t, consumerDir, "cmd/gen/main.go", "package main\n\nfunc main() {}\n", 0o600)
	writeConsumerFile(t, consumerDir, "internal/in/in.go", "package in\n\nconst Origin = \"local-subapp\"\n", 0o600)
	writeConsumerFile(t, consumerDir, "main.go", strings.Join([]string{
		"package main",
		"",
		"import (",
		"\t\"github.com/golusoris/golusoris\"",
		"\t\"github.com/golusoris/golusoris/examples/app/internal/in\"",
		")",
		"",
		"func main() { println(golusoris.Version, in.Origin) }",
		"",
	}, "\n"), 0o640)
	writeConsumerFile(t, consumerDir, "main_test.go", strings.Join([]string{
		"package main",
		"",
		"import (",
		"\t\"testing\"",
		"",
		"\t\"github.com/golusoris/golusoris/examples/app/internal/in\"",
		")",
		"",
		"func TestSubAppLocalImport(t *testing.T) {",
		"\tif in.Origin != \"local-subapp\" {",
		"\t\tt.Fatalf(\"got %q, want local-subapp\", in.Origin)",
		"\t}",
		"}",
		"",
	}, "\n"), 0o600)
	return consumerDir
}

// assertAppBelowMovedModuleMigrated verifies longest-prefix resolution kept sub-app imports and local tool directive.
func assertAppBelowMovedModuleMigrated(t *testing.T) {
	t.Helper()
	mainStr := string(readFileState(t, "main.go").data)
	require.Contains(t, mainStr, `"github.com/plurano/golusoris"`)
	require.Contains(t, mainStr, `"github.com/golusoris/golusoris/examples/app/internal/in"`)
	require.NotContains(t, mainStr, "github.com/plurano/golusoris/examples/app")

	modStr := string(readFileState(t, "go.mod").data)
	require.Contains(t, modStr, "module github.com/golusoris/golusoris/examples/app\n")
	require.Contains(t, modStr, "tool github.com/golusoris/golusoris/examples/app/cmd/gen\n")
	require.Contains(t, modStr, "github.com/plurano/golusoris v0.2.0")
	require.NotContains(t, modStr, "github.com/plurano/golusoris/examples/app")

	ctx, cancel := context.WithTimeout(t.Context(), movedTestTimeout)
	defer cancel()
	testOut, testErr := runGoCommand(ctx, newBumpRunner(t), "test", "./...")
	require.NoError(t, testErr, testOut)
}

// TestBumpMoved_toolDirectiveBelowMainModuleStays verifies app-local tool directives stay while external moved tools move.
//
//nolint:paralleltest // Mutates environment and process working directory.
func TestBumpMoved_toolDirectiveBelowMainModuleStays(t *testing.T) {
	requireGoTool(t)
	proxyURL := setupMovedBumpProxy(t)
	consumerDir := filepath.Join(t.TempDir(), "app")
	writeConsumerFile(t, consumerDir, "go.mod", strings.Join([]string{
		"module github.com/golusoris/app",
		"",
		"go 1.24",
		"",
		"tool (",
		"\tgithub.com/golusoris/app/cmd/gen",
		"\tgithub.com/golusoris/golusoris",
		")",
		"",
		"require github.com/golusoris/golusoris v0.1.0",
		"",
	}, "\n"), 0o600)
	writeConsumerFile(t, consumerDir, "cmd/gen/main.go", "package main\n\nfunc main() {}\n", 0o600)
	writeConsumerFile(t, consumerDir, "main.go", strings.Join([]string{
		"package main",
		"",
		"import \"github.com/golusoris/golusoris\"",
		"",
		"func main() { println(golusoris.Version) }",
		"",
	}, "\n"), 0o600)
	configureBumpEnv(t, proxyURL, consumerDir)

	_, err := executeMovedBumpCaptured(t, "v0.2.0")
	require.NoError(t, err)
	modAfter := string(readFileState(t, "go.mod").data)
	require.Contains(t, modAfter, "github.com/golusoris/app/cmd/gen")
	require.Contains(t, modAfter, "github.com/plurano/golusoris")
	require.NotContains(t, modAfter, "github.com/plurano/app")
}

// TestBumpMoved_toolOfRequiredModuleBelowMainModuleMoves verifies a separately required module below the main module's
// path gets its tool line moved, while the app's own tool stays.
//
//nolint:paralleltest // Mutates environment and process working directory.
func TestBumpMoved_toolOfRequiredModuleBelowMainModuleMoves(t *testing.T) {
	requireGoTool(t)
	proxyDir, proxyURL := setupMovedBumpProxyWithDir(t)
	tool := map[string]string{"cmd/lint/main.go": "package main\n\nfunc main() {}\n"}
	publishProxyModule(t, proxyDir, legacyFrameworkPath+"/app/tools", proxyModuleRelease{version: "v0.1.0", files: tool})
	publishProxyModule(t, proxyDir, movedFrameworkPath+"/app/tools", proxyModuleRelease{version: "v0.2.0", files: tool})
	consumerDir := filepath.Join(t.TempDir(), "app")
	writeConsumerFile(t, consumerDir, "go.mod", strings.Join([]string{
		"module github.com/golusoris/golusoris/app",
		"",
		"go 1.24",
		"",
		"tool (",
		"\tgithub.com/golusoris/golusoris/app/cmd/gen",
		"\tgithub.com/golusoris/golusoris/app/tools/cmd/lint",
		")",
		"",
		"require (",
		"\tgithub.com/golusoris/golusoris v0.1.0",
		"\tgithub.com/golusoris/golusoris/app/tools v0.1.0",
		")",
		"",
	}, "\n"), 0o600)
	writeConsumerFile(t, consumerDir, "cmd/gen/main.go", "package main\n\nfunc main() {}\n", 0o600)
	writeConsumerFile(t, consumerDir, "main.go", strings.Join([]string{
		"package main",
		"",
		"import \"github.com/golusoris/golusoris\"",
		"",
		"func main() { println(golusoris.Version) }",
		"",
	}, "\n"), 0o600)
	configureBumpEnv(t, proxyURL, consumerDir)

	_, err := executeMovedBumpCaptured(t, "v0.2.0")
	require.NoError(t, err)
	modAfter := string(readFileState(t, "go.mod").data)
	require.Contains(t, modAfter, "\tgithub.com/golusoris/golusoris/app/cmd/gen\n")
	require.Contains(t, modAfter, "\tgithub.com/plurano/golusoris/app/tools/cmd/lint\n")
	require.Contains(t, modAfter, "github.com/plurano/golusoris/app/tools v0.2.0")
	require.NotContains(t, modAfter, "github.com/golusoris/golusoris/app/tools")
	require.NotContains(t, modAfter, "github.com/plurano/golusoris/app/cmd/gen")
}

// TestBumpMoved_hyphenOwnerPrefixUntouched verifies github.com/golusoris-x/y stays untouched.
//
//nolint:paralleltest // Mutates environment and process working directory.
func TestBumpMoved_hyphenOwnerPrefixUntouched(t *testing.T) {
	requireGoTool(t)
	proxyDir, proxyURL := setupMovedBumpProxyWithDir(t)
	publishProxyModule(t, proxyDir, "github.com/golusoris-x/y", proxyModuleRelease{
		version: "v0.1.0",
		files:   map[string]string{"y.go": "package y\n\nconst Value = \"hyphen\"\n"},
	})
	consumerDir := filepath.Join(t.TempDir(), "consumer")
	writeConsumerFile(t, consumerDir, "go.mod", strings.Join([]string{
		"module example.com/consumer",
		"",
		"go 1.22",
		"",
		"require (",
		"\tgithub.com/golusoris-x/y v0.1.0",
		"\tgithub.com/golusoris/golusoris v0.1.0",
		")",
		"",
	}, "\n"), 0o600)
	writeConsumerFile(t, consumerDir, "main.go", strings.Join([]string{
		"package main",
		"",
		"import (",
		"\t\"github.com/golusoris-x/y\"",
		"\t\"github.com/golusoris/golusoris\"",
		")",
		"",
		"func main() { println(golusoris.Version, y.Value) }",
		"",
	}, "\n"), 0o600)
	writeConsumerFile(t, consumerDir, "only_hyphen.go", "package main\n\nimport \"github.com/golusoris-x/y\"\n\nvar HyphenVal = y.Value\n", 0o640)
	configureBumpEnv(t, proxyURL, consumerDir)
	hyphenBefore := readFileState(t, "only_hyphen.go")

	stdout, err := executeMovedBumpCaptured(t, "v0.2.0")
	require.NoError(t, err)
	require.Contains(t, stdout, "Rewrote moved imports in 1 file(s).\n")
	assertFileStateEqual(t, "only_hyphen.go", hyphenBefore)
	assertHyphenNeighborPreserved(t)
}

// assertHyphenNeighborPreserved verifies github.com/golusoris-x/y survived in main.go, go.mod, and go build.
func assertHyphenNeighborPreserved(t *testing.T) {
	t.Helper()
	mainStr := string(readFileState(t, "main.go").data)
	require.Contains(t, mainStr, `"github.com/plurano/golusoris"`)
	require.Contains(t, mainStr, `"github.com/golusoris-x/y"`)

	modStr := string(readFileState(t, "go.mod").data)
	require.Contains(t, modStr, "github.com/plurano/golusoris v0.2.0")
	require.Contains(t, modStr, "github.com/golusoris-x/y v0.1.0")
	require.NotContains(t, modStr, "plurano-x")
	require.NotContains(t, modStr, "github.com/golusoris/")

	ctx, cancel := context.WithTimeout(t.Context(), movedTestTimeout)
	defer cancel()
	buildOut, buildErr := runGoCommand(ctx, newBumpRunner(t), "build", "./...")
	require.NoError(t, buildErr, buildOut)
}

// TestBumpMoved_otherOldOwnerModulesStay verifies modules outside the framework path keep their import, version, and tool line.
//
//nolint:paralleltest // Mutates environment and process working directory.
func TestBumpMoved_otherOldOwnerModulesStay(t *testing.T) {
	requireGoTool(t)
	proxyDir, proxyURL := setupMovedBumpProxyWithDir(t)
	publishProxyModule(t, proxyDir, "github.com/golusoris/goenvoy/metadata", proxyModuleRelease{
		version: "v0.1.0",
		files: map[string]string{
			"metadata.go":     "package metadata\n\nconst Value = \"goenvoy\"\n",
			"cmd/gen/main.go": "package main\n\nfunc main() {}\n",
		},
	})
	publishProxyModule(t, proxyDir, "github.com/golusoris/golusoris-x", proxyModuleRelease{
		version: "v0.1.0",
		files:   map[string]string{"x.go": "package x\n\nconst Value = \"hyphen\"\n"},
	})
	consumerDir := setupOtherOldOwnerConsumer(t)
	configureBumpEnv(t, proxyURL, consumerDir)
	othersBefore := readFileState(t, "others.go")

	stdout, err := executeMovedBumpCaptured(t, "v0.2.0")
	require.NoError(t, err)
	require.Contains(t, stdout, "Running: go get github.com/plurano/golusoris@v0.2.0\n")
	require.Contains(t, stdout, "Rewrote moved imports in 1 file(s).\n")
	assertFileStateEqual(t, "others.go", othersBefore)
	assertOtherOldOwnerModulesKept(t)
}

// TestBumpMoved_replaceOnOtherOldOwnerModuleAllowed verifies a replace outside the framework path neither stops the bump nor changes.
//
//nolint:paralleltest // Mutates environment and process working directory.
func TestBumpMoved_replaceOnOtherOldOwnerModuleAllowed(t *testing.T) {
	requireGoTool(t)
	proxyURL := setupMovedBumpProxy(t)
	consumerDir := setupOtherOldOwnerConsumer(t)
	const replaces = "\nreplace github.com/golusoris/goenvoy/metadata => ./local/metadata\n" +
		"\nreplace github.com/golusoris/golusoris-x => ./local/x\n"
	modPath := filepath.Join(consumerDir, "go.mod")
	writeConsumerFile(t, consumerDir, "go.mod", string(readFileState(t, modPath).data)+replaces, 0o600)
	writeConsumerFile(t, consumerDir, "local/metadata/go.mod", "module github.com/golusoris/goenvoy/metadata\n\ngo 1.22\n", 0o600)
	writeConsumerFile(t, consumerDir, "local/metadata/metadata.go", "package metadata\n\nconst Value = \"local\"\n", 0o600)
	writeConsumerFile(t, consumerDir, "local/metadata/cmd/gen/main.go", "package main\n\nfunc main() {}\n", 0o600)
	writeConsumerFile(t, consumerDir, "local/x/go.mod", "module github.com/golusoris/golusoris-x\n\ngo 1.22\n", 0o600)
	writeConsumerFile(t, consumerDir, "local/x/x.go", "package x\n\nconst Value = \"local\"\n", 0o600)
	configureBumpEnv(t, proxyURL, consumerDir)

	_, err := executeMovedBumpCaptured(t, "v0.2.0")
	require.NoError(t, err)
	require.Contains(t, string(readFileState(t, "go.mod").data), replaces)
	assertOtherOldOwnerModulesKept(t)
}

// setupOtherOldOwnerConsumer writes an application that uses the framework and two unrelated modules of the old owner.
func setupOtherOldOwnerConsumer(t *testing.T) string {
	t.Helper()
	consumerDir := filepath.Join(t.TempDir(), "consumer")
	writeConsumerFile(t, consumerDir, "go.mod", strings.Join([]string{
		"module example.com/consumer",
		"",
		"go 1.24",
		"",
		"tool github.com/golusoris/goenvoy/metadata/cmd/gen",
		"",
		"require (",
		"\tgithub.com/golusoris/goenvoy/metadata v0.1.0",
		"\tgithub.com/golusoris/golusoris v0.1.0",
		"\tgithub.com/golusoris/golusoris-x v0.1.0",
		")",
		"",
	}, "\n"), 0o600)
	writeConsumerFile(t, consumerDir, "main.go", strings.Join([]string{
		"package main",
		"",
		"import (",
		"\t\"github.com/golusoris/goenvoy/metadata\"",
		"\t\"github.com/golusoris/golusoris\"",
		")",
		"",
		"func main() { println(golusoris.Version, metadata.Value, hyphenValue) }",
		"",
	}, "\n"), 0o600)
	writeConsumerFile(t, consumerDir, "others.go", strings.Join([]string{
		"package main",
		"",
		"import x \"github.com/golusoris/golusoris-x\"",
		"",
		"const hyphenValue = x.Value",
		"",
	}, "\n"), 0o600)
	return consumerDir
}

// assertOtherOldOwnerModulesKept checks that only the framework moved and that the application still builds.
func assertOtherOldOwnerModulesKept(t *testing.T) {
	t.Helper()
	mainStr := string(readFileState(t, "main.go").data)
	require.Contains(t, mainStr, `"github.com/plurano/golusoris"`)
	require.Contains(t, mainStr, `"github.com/golusoris/goenvoy/metadata"`)

	modStr := string(readFileState(t, "go.mod").data)
	require.Contains(t, modStr, "github.com/plurano/golusoris v0.2.0")
	require.Contains(t, modStr, "tool github.com/golusoris/goenvoy/metadata/cmd/gen\n")
	require.Contains(t, modStr, "github.com/golusoris/goenvoy/metadata v0.1.0")
	require.Contains(t, modStr, "github.com/golusoris/golusoris-x v0.1.0")
	require.NotContains(t, modStr, "github.com/golusoris/golusoris v")
	require.NotContains(t, modStr, "github.com/plurano/goenvoy")
	require.NotContains(t, modStr, "github.com/plurano/golusoris-x")

	ctx, cancel := context.WithTimeout(t.Context(), movedTestTimeout)
	defer cancel()
	buildOut, buildErr := runGoCommand(ctx, newBumpRunner(t), "build", "./...")
	require.NoError(t, buildErr, buildOut)
}

// TestResolveMovedPath_onlyFrameworkPath verifies which module paths move at the framework path boundary.
func TestResolveMovedPath_onlyFrameworkPath(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]string{
		"github.com/golusoris/golusoris":             "github.com/plurano/golusoris",
		"github.com/golusoris/golusoris/core":        "github.com/plurano/golusoris/core",
		"github.com/golusoris/golusoris/submod/v2":   "github.com/plurano/golusoris/submod/v2",
		"github.com/golusoris/golusoris-x":           "",
		"github.com/golusoris/goenvoy/metadata":      "",
		"github.com/golusoris":                       "",
		"github.com/plurano/golusoris":               "",
		"example.com/github.com/golusoris/golusoris": "",
	} {
		got, moved := resolveMovedPath(path)
		require.Equal(t, want != "", moved, path)
		if want == "" {
			want = path
		}
		require.Equal(t, want, got, path)
	}
	require.True(t, isMovedFrameworkPath("github.com/plurano/golusoris"))
	require.True(t, isMovedFrameworkPath("github.com/plurano/golusoris/core"))
	require.False(t, isMovedFrameworkPath("github.com/plurano/golusoris-x"))
	require.False(t, isMovedFrameworkPath("github.com/plurano/goenvoy"))
	require.False(t, isMovedFrameworkPath("github.com/golusoris/golusoris"))
}

// TestBumpMoved_nestedModuleTwoDirsDeepUntouched verifies a nested module two directories deep stays untouched.
//
//nolint:paralleltest // Mutates environment and process working directory.
func TestBumpMoved_nestedModuleTwoDirsDeepUntouched(t *testing.T) {
	requireGoTool(t)
	proxyURL := setupMovedBumpProxy(t)
	consumerDir := setupConsumerModule(t, "")
	writeConsumerFile(t, consumerDir, "examples/subapp/go.mod", strings.Join([]string{
		"module github.com/golusoris/subapp",
		"",
		"go 1.22",
		"",
		"require github.com/golusoris/golusoris v0.1.0",
		"",
	}, "\n"), 0o640)
	writeConsumerFile(t, consumerDir, "examples/subapp/app.go", "package subapp\n\nimport \"github.com/golusoris/golusoris\"\n\nvar V = golusoris.Version\n", 0o640)
	writeConsumerFile(t, consumerDir, "examples/subapp/pkg/pkg.go", "package pkg\n\nimport \"github.com/golusoris/golusoris\"\n\nvar P = golusoris.Version\n", 0o600)
	writeConsumerFile(t, consumerDir, "examples/subapp/app_test.go", "package subapp\n\nimport (\n\t\"testing\"\n\t\"github.com/golusoris/golusoris\"\n)\n\nfunc TestApp(t *testing.T) { _ = golusoris.Version }\n", 0o600)
	configureBumpEnv(t, proxyURL, consumerDir)

	nestedModBefore := readFileState(t, "examples/subapp/go.mod")
	nestedAppBefore := readFileState(t, "examples/subapp/app.go")
	nestedPkgBefore := readFileState(t, "examples/subapp/pkg/pkg.go")
	nestedTestBefore := readFileState(t, "examples/subapp/app_test.go")

	stdout, err := executeMovedBumpCaptured(t, "v0.2.0")
	require.NoError(t, err)
	require.Contains(t, stdout, "Rewrote moved imports in 1 file(s).\n")
	assertFileStateEqual(t, "examples/subapp/go.mod", nestedModBefore)
	assertFileStateEqual(t, "examples/subapp/app.go", nestedAppBefore)
	assertFileStateEqual(t, "examples/subapp/pkg/pkg.go", nestedPkgBefore)
	assertFileStateEqual(t, "examples/subapp/app_test.go", nestedTestBefore)
}

// TestBumpMoved_rewriteFailureRestoresChangedFilesAndPerms verifies earlier rewritten files and modes roll back on parse failure.
//
//nolint:paralleltest // Mutates environment and process working directory.
func TestBumpMoved_rewriteFailureRestoresChangedFilesAndPerms(t *testing.T) {
	requireGoTool(t)
	proxyURL := setupMovedBumpProxy(t)
	consumerDir := filepath.Join(t.TempDir(), "consumer")
	writeConsumerFile(t, consumerDir, "go.mod", "module example.com/consumer\n\ngo 1.22\n\nrequire github.com/golusoris/golusoris v0.1.0\n", 0o640)
	writeConsumerFile(t, consumerDir, "a_first.go", "package main\n\nimport \"github.com/golusoris/golusoris\"\n\nvar First = golusoris.Version\n", 0o640)
	writeConsumerFile(t, consumerDir, "b_second.go", "package main\n\nimport \"github.com/golusoris/golusoris\"\n\nvar Second = golusoris.Version\n", 0o600)
	writeConsumerFile(t, consumerDir, "z_broken.go", "package main\n\nimport \"github.com/golusoris/golusoris\"\n\nfunc broken(\n", 0o750)
	configureBumpEnv(t, proxyURL, consumerDir)

	modBefore := readFileState(t, "go.mod")
	firstBefore := readFileState(t, "a_first.go")
	secondBefore := readFileState(t, "b_second.go")
	brokenBefore := readFileState(t, "z_broken.go")

	temp := isolateRecoveryTemp(t)
	_, err := executeMovedBumpCaptured(t, "v0.2.0")
	require.Error(t, err)
	require.ErrorContains(t, err, "z_broken.go")
	require.NotContains(t, err.Error(), "a go process may still be running")
	require.Empty(t, recoveryDirs(t, temp))

	assertFileStateEqual(t, "go.mod", modBefore)
	assertFileStateEqual(t, "a_first.go", firstBefore)
	assertFileStateEqual(t, "b_second.go", secondBefore)
	assertFileStateEqual(t, "z_broken.go", brokenBefore)
	require.NoFileExists(t, "go.sum")
}

// TestBumpMoved_goModEditLeadingStderr verifies leading stderr noise before `go mod edit -json` output is ignored.
//
//nolint:paralleltest // Mutates PATH, environment, and process working directory.
func TestBumpMoved_goModEditLeadingStderr(t *testing.T) {
	requireGoTool(t)
	parsed, decodeErr := decodeGoModEditJSON(
		"{\n\t\"Module\": {\"Path\": \"example.com/consumer\"},\n\t\"Tool\": [{\"Path\": \"github.com/golusoris/golusoris\"}]\n}\n",
	)
	require.NoError(t, decodeErr)
	require.Equal(t, []goModTool{{Path: legacyFrameworkPath}}, parsed.Tool)

	proxyURL := setupMovedBumpProxy(t)
	consumerDir := setupConsumerModule(t, "")
	writeConsumerFile(t, consumerDir, "go.mod", strings.Join([]string{
		"module example.com/consumer",
		"",
		"go 1.24",
		"",
		"tool github.com/golusoris/golusoris",
		"",
		"require github.com/golusoris/golusoris v0.1.0",
		"",
	}, "\n"), 0o600)
	installStderrGoShim(t)
	configureBumpEnv(t, proxyURL, consumerDir)

	_, err := executeMovedBumpCaptured(t, "v0.2.0")
	require.NoError(t, err)
	modAfter := string(readFileState(t, "go.mod").data)
	require.Contains(t, modAfter, "tool github.com/plurano/golusoris\n")
}

// realGoPath returns the real go tool; with a shim already on PATH a lookup would find the shim, which then calls itself.
func realGoPath(t *testing.T) string {
	t.Helper()
	if known := os.Getenv("GOLUSORIS_TEST_REAL_GO"); known != "" {
		return known
	}
	found, err := exec.LookPath("go")
	require.NoError(t, err)
	return found
}

// TestGoHelperShim_secondInstallReachesRealGo verifies a shim installed over another one still runs the real go tool.
//
//nolint:paralleltest // Mutates environment.
func TestGoHelperShim_secondInstallReachesRealGo(t *testing.T) {
	requireGoTool(t)
	installGoHelperShim(t, "pass-through")
	installGoHelperShim(t, "pass-through")
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, "go", "env", "GOOS").CombinedOutput()
	require.NoError(t, err, string(out))
	require.Equal(t, runtime.GOOS, strings.TrimSpace(string(out)))
}

// installStderrGoShim prepends a wrapper executable named `go` that emits stderr lines before invoking real `go`.
func installStderrGoShim(t *testing.T) {
	t.Helper()
	realGo := realGoPath(t)
	shimDir := filepath.Join(t.TempDir(), "shim")
	require.NoError(t, os.MkdirAll(shimDir, 0o750))

	if runtime.GOOS == "windows" {
		script := "@echo [WARN] shim stderr line 1 1>&2\r\n@echo {shim} stderr line 2 1>&2\r\n@\"%GOLUSORIS_TEST_REAL_GO%\" %*\r\n"
		require.NoError(t, os.WriteFile(filepath.Join(shimDir, "go.bat"), []byte(script), 0o750))
	} else {
		script := "#!/bin/sh\necho '[WARN] shim stderr line 1' >&2\necho '{shim} stderr line 2' >&2\nexec \"$GOLUSORIS_TEST_REAL_GO\" \"$@\"\n"
		require.NoError(t, os.WriteFile(filepath.Join(shimDir, "go"), []byte(script), 0o750))
	}
	t.Setenv("GOLUSORIS_TEST_REAL_GO", realGo)
	t.Setenv("PATH", shimDir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// TestBumpMoved_symlinkOutsideRefusedBeforeChanges verifies an outside .go symlink is refused by name with zero edits.
//
//nolint:paralleltest // Mutates environment and process working directory.
func TestBumpMoved_symlinkOutsideRefusedBeforeChanges(t *testing.T) {
	requireGoTool(t)
	proxyURL := setupMovedBumpProxy(t)
	outsideDir := filepath.Join(t.TempDir(), "outside")
	writeConsumerFile(t, outsideDir, "secret.go", "package sub\n\nimport \"github.com/golusoris/golusoris\"\n\nvar Secret = golusoris.Version\n", 0o640)
	outsideFile := filepath.Join(outsideDir, "secret.go")

	consumerDir := filepath.Join(t.TempDir(), "consumer")
	writeConsumerFile(t, consumerDir, "go.mod", "module example.com/consumer\n\ngo 1.22\n\nrequire github.com/golusoris/golusoris v0.1.0\n", 0o640)
	writeConsumerFile(t, consumerDir, "a_first.go", "package main\n\nimport \"github.com/golusoris/golusoris\"\n\nfunc main() { println(golusoris.Version) }\n", 0o640)
	linkPath := filepath.Join(consumerDir, "sub", "z_outside_link.go")
	require.NoError(t, os.MkdirAll(filepath.Dir(linkPath), 0o750))
	if symlinkErr := os.Symlink(outsideFile, linkPath); symlinkErr != nil {
		t.Skipf("system cannot create symlinks: %v", symlinkErr)
	}
	configureBumpEnv(t, proxyURL, consumerDir)

	modBefore := readFileState(t, "go.mod")
	firstBefore := readFileState(t, "a_first.go")
	outsideBefore := readFileState(t, outsideFile)

	_, err := executeMovedBumpCaptured(t, "v0.2.0")
	require.Error(t, err)
	require.ErrorIs(t, err, errSymlinkOutsideModule)
	require.ErrorContains(t, err, "z_outside_link.go")

	assertFileStateEqual(t, "go.mod", modBefore)
	assertFileStateEqual(t, "a_first.go", firstBefore)
	assertFileStateEqual(t, outsideFile, outsideBefore)
	require.NoFileExists(t, "go.sum")
}

// TestBumpMoved_symlinkInsideModuleAllowed verifies a .go symlink pointing inside the module succeeds cleanly.
//
//nolint:paralleltest // Mutates environment and process working directory.
func TestBumpMoved_symlinkInsideModuleAllowed(t *testing.T) {
	requireGoTool(t)
	proxyURL := setupMovedBumpProxy(t)
	consumerDir := filepath.Join(t.TempDir(), "consumer")
	writeConsumerFile(t, consumerDir, "go.mod", "module example.com/consumer\n\ngo 1.22\n\nrequire github.com/golusoris/golusoris v0.1.0\n", 0o640)
	writeConsumerFile(t, consumerDir, "internal/helper/helper.go", "package helper\n\nimport \"github.com/golusoris/golusoris\"\n\nvar V = golusoris.Version\n", 0o640)
	writeConsumerFile(t, consumerDir, "main.go", strings.Join([]string{
		"package main",
		"",
		"import (",
		"\t\"example.com/consumer/internal/helper\"",
		"\t_ \"example.com/consumer/pkg/alias\"",
		"\t\"github.com/golusoris/golusoris\"",
		")",
		"",
		"func main() { println(golusoris.Version, helper.V) }",
		"",
	}, "\n"), 0o640)
	aliasLink := filepath.Join(consumerDir, "pkg", "alias", "helper.go")
	require.NoError(t, os.MkdirAll(filepath.Dir(aliasLink), 0o750))
	relTarget := filepath.Join("..", "..", "internal", "helper", "helper.go")
	if symlinkErr := os.Symlink(relTarget, aliasLink); symlinkErr != nil {
		t.Skipf("system cannot create symlinks: %v", symlinkErr)
	}
	configureBumpEnv(t, proxyURL, consumerDir)

	stdout, err := executeMovedBumpCaptured(t, "v0.2.0")
	require.NoError(t, err)
	require.Contains(t, stdout, "Rewrote moved imports in 2 file(s).\n")

	linkInfo, statErr := os.Lstat("pkg/alias/helper.go")
	require.NoError(t, statErr)
	require.NotZero(t, linkInfo.Mode()&fs.ModeSymlink)

	ctx, cancel := context.WithTimeout(t.Context(), movedTestTimeout)
	defer cancel()
	buildOut, buildErr := runGoCommand(ctx, newBumpRunner(t), "build", "./...")
	require.NoError(t, buildErr, buildOut)
}

// TestBuildImportRewriteMap_onlyRequiredModules verifies the map holds the moved requirements and the pinned main module, not the whole owner.
func TestBuildImportRewriteMap_onlyRequiredModules(t *testing.T) {
	t.Parallel()
	moved := []movedRequirement{{oldPath: "github.com/golusoris/golusoris", newPath: "github.com/plurano/golusoris"}}
	require.Equal(t, map[string]string{
		"github.com/golusoris/golusoris": "github.com/plurano/golusoris",
		"github.com/golusoris/app":       "github.com/golusoris/app",
	}, buildImportRewriteMap("github.com/golusoris/app", moved))
	require.Equal(t, map[string]string{
		"github.com/golusoris/golusoris": "github.com/plurano/golusoris",
	}, buildImportRewriteMap("", moved))
	require.Empty(t, buildImportRewriteMap("", nil))
}

// TestBumpMoved_goModEditStdoutShimRejected verifies stdout shim log lines or non-Module JSON fail before edits.
//
//nolint:paralleltest // Mutates PATH, environment, and process working directory.
func TestBumpMoved_goModEditStdoutShimRejected(t *testing.T) {
	requireGoTool(t)
	assertDecodeGoModEditJSONRejectsInvalid(t)
	assertStdoutShimRejectedBeforeEdits(t, `{"level":"warn","msg":"x"}`)
	assertStdoutShimRejectedBeforeEdits(t, "[WARN] mise stdout line")
}

// assertDecodeGoModEditJSONRejectsInvalid verifies decodeGoModEditJSON accepts only one JSON object with a Module key.
func assertDecodeGoModEditJSONRejectsInvalid(t *testing.T) {
	t.Helper()
	invalidPayloads := []string{
		"",
		"null\n",
		"[]\n",
		`{"level":"warn","msg":"x"}` + "\n",
		`{"level":"warn","module":"shim"}` + "\n",
		`{"Module":null}` + "\n",
		`{"Module":"not-an-object"}` + "\n",
		`{"level":"warn","msg":"x"}` + "\n" + `{"Module":{"Path":"example.com/m"}}` + "\n",
		"[WARN] shim line\n" + `{"Module":{"Path":"example.com/m"}}` + "\n",
		`{"Module":{"Path":"example.com/m"}}` + "\n[WARN] trailing\n",
	}
	for _, payload := range invalidPayloads {
		_, err := decodeGoModEditJSON(payload)
		require.Error(t, err, "expected error for payload %q", payload)
	}
}

// assertStdoutShimRejectedBeforeEdits runs bump behind a shim emitting stdoutLine on `go mod edit -json` stdout.
func assertStdoutShimRejectedBeforeEdits(t *testing.T, stdoutLine string) {
	t.Helper()
	proxyURL := setupMovedBumpProxy(t)
	consumerDir := filepath.Join(t.TempDir(), "consumer")
	writeConsumerFile(t, consumerDir, "go.mod", strings.Join([]string{
		"module example.com/consumer",
		"",
		"go 1.22",
		"",
		"require github.com/golusoris/golusoris v0.1.0",
		"",
		"replace github.com/golusoris/golusoris => ../local-fork",
		"",
	}, "\n"), 0o640)
	writeConsumerFile(
		t,
		consumerDir,
		"main.go",
		"package main\n\nimport \"github.com/golusoris/golusoris\"\n\nfunc main() { println(golusoris.Version) }\n",
		0o640,
	)
	installStdoutNoiseGoShim(t, stdoutLine)
	configureBumpEnv(t, proxyURL, consumerDir)

	modBefore := readFileState(t, "go.mod")
	mainBefore := readFileState(t, "main.go")

	_, err := executeMovedBumpCaptured(t, "v0.2.0")
	require.Error(t, err)
	require.ErrorContains(t, err, "decode go mod edit json")
	assertFileStateEqual(t, "go.mod", modBefore)
	assertFileStateEqual(t, "main.go", mainBefore)
}

// installStdoutNoiseGoShim installs a `go` shim that prints stdoutLine to stdout before `go mod edit -json`.
func installStdoutNoiseGoShim(t *testing.T, stdoutLine string) {
	t.Helper()
	installGoHelperShim(t, "stdout-noise")
	t.Setenv("GOLUSORIS_TEST_STDOUT_NOISE", stdoutLine)
}

// TestBumpMoved_symlinkToNestedModuleAndVendorSkipped verifies symlinks into nested modules or vendor stay untouched.
//
//nolint:paralleltest // Mutates environment and process working directory.
func TestBumpMoved_symlinkToNestedModuleAndVendorSkipped(t *testing.T) {
	requireGoTool(t)
	proxyURL := setupMovedBumpProxy(t)
	consumerDir := setupConsumerModule(t, "")
	writeConsumerFile(t, consumerDir, "nested/go.mod", "module example.com/consumer/nested\n\ngo 1.22\n\nrequire github.com/golusoris/golusoris v0.1.0\n", 0o640)
	writeConsumerFile(t, consumerDir, "nested/source.go", "//go:build ignore\n\npackage main\n\nimport \"github.com/golusoris/golusoris\"\n\nvar Nested = golusoris.Version\n", 0o640)
	writeConsumerFile(t, consumerDir, "vendor/example.com/dep/dep.go", "//go:build ignore\n\npackage main\n\nimport \"github.com/golusoris/golusoris\"\n\nvar Vendored = golusoris.Version\n", 0o640)
	if symlinkErr := os.Symlink(filepath.Join("nested", "source.go"), filepath.Join(consumerDir, "alias.go")); symlinkErr != nil {
		t.Skipf("system cannot create symlinks: %v", symlinkErr)
	}
	if symlinkErr := os.Symlink(filepath.Join("vendor", "example.com", "dep", "dep.go"), filepath.Join(consumerDir, "vendor_alias.go")); symlinkErr != nil {
		t.Skipf("system cannot create symlinks: %v", symlinkErr)
	}
	configureBumpEnv(t, proxyURL, consumerDir)

	nestedModBefore := readFileState(t, "nested/go.mod")
	nestedSrcBefore := readFileState(t, "nested/source.go")
	vendorSrcBefore := readFileState(t, "vendor/example.com/dep/dep.go")

	stdout, err := executeMovedBumpCaptured(t, "v0.2.0")
	require.NoError(t, err)
	require.Contains(t, stdout, "Rewrote moved imports in 1 file(s).\n")
	assertFileStateEqual(t, "nested/go.mod", nestedModBefore)
	assertFileStateEqual(t, "nested/source.go", nestedSrcBefore)
	assertFileStateEqual(t, "vendor/example.com/dep/dep.go", vendorSrcBefore)
}

// TestBumpMoved_atomicRewriteAndRecoveryFile verifies copy-then-rename rewrites, symlink preservation, and recovery files.
//
//nolint:paralleltest // Mutates environment and process working directory.
func TestBumpMoved_atomicRewriteAndRecoveryFile(t *testing.T) {
	requireGoTool(t)
	assertInjectedRenameFailureLeavesSourceUntouched(t)
	assertReadOnlyDirRewriteLeavesSourceUntouched(t)
	assertEarlySymlinkStaysSymlinkWithTargetRewritten(t)
}

// assertInjectedRenameFailureLeavesSourceUntouched checks the backup before rename and source cleanup on failure.
func assertInjectedRenameFailureLeavesSourceUntouched(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "source.go")
	writeConsumerFile(t, dir, "source.go", "package p\n\nimport \"github.com/golusoris/golusoris\"\n\nvar V = golusoris.Version\n", 0o640)
	before := readFileState(t, srcPath)

	recovery := migrationRecovery{dir: t.TempDir()}
	_, err := rewriteOneModuleFileWithRename(
		srcPath,
		map[string]string{legacyFrameworkPath: movedFrameworkPath},
		&recovery,
		func(_, _ string) error {
			copies, readErr := os.ReadDir(recovery.dir)
			require.NoError(t, readErr)
			require.Len(t, copies, 1)
			copyPath := filepath.Join(recovery.dir, copies[0].Name())
			require.Equal(t, before.data, readFileState(t, copyPath).data)
			return errors.New("simulated rename failure")
		},
	)
	require.ErrorContains(t, err, "simulated rename failure")
	require.Empty(t, recovery.snapshots)
	assertFileStateEqual(t, srcPath, before)
	assertNoTempCopiesInDir(t, dir)
}

// assertReadOnlyDirRewriteLeavesSourceUntouched verifies a failed copy creation in a read-only dir leaves source intact.
func assertReadOnlyDirRewriteLeavesSourceUntouched(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		return
	}
	roDir := filepath.Join(t.TempDir(), "readonly")
	srcPath := filepath.Join(roDir, "source.go")
	writeConsumerFile(t, roDir, "source.go", "package p\n\nimport \"github.com/golusoris/golusoris\"\n\nvar V = golusoris.Version\n", 0o640)
	before := readFileState(t, srcPath)
	require.NoError(t, os.Chmod(roDir, 0o550))
	t.Cleanup(func() { _ = os.Chmod(roDir, 0o750) })

	recovery := migrationRecovery{dir: t.TempDir()}
	_, err := rewriteOneModuleFile(srcPath, map[string]string{legacyFrameworkPath: movedFrameworkPath}, &recovery)
	require.Error(t, err)
	assertFileStateEqual(t, srcPath, before)
	entries, dirErr := os.ReadDir(roDir)
	require.NoError(t, dirErr)
	require.Len(t, entries, 1)
}

// assertEarlySymlinkStaysSymlinkWithTargetRewritten verifies rewriting via an early-sorted symlink updates only its target.
func assertEarlySymlinkStaysSymlinkWithTargetRewritten(t *testing.T) {
	t.Helper()
	proxyURL := setupMovedBumpProxy(t)
	consumerDir := filepath.Join(t.TempDir(), "consumer")
	writeConsumerFile(t, consumerDir, "go.mod", "module example.com/consumer\n\ngo 1.22\n\nrequire github.com/golusoris/golusoris v0.1.0\n", 0o640)
	writeConsumerFile(t, consumerDir, "z_real/real.go", "package main\n\nimport \"github.com/golusoris/golusoris\"\n\nfunc main() { println(golusoris.Version) }\n", 0o640)
	linkPath := filepath.Join(consumerDir, "a_alias.go")
	if symlinkErr := os.Symlink(filepath.Join("z_real", "real.go"), linkPath); symlinkErr != nil {
		t.Skipf("system cannot create symlinks: %v", symlinkErr)
	}
	configureBumpEnv(t, proxyURL, consumerDir)
	targetPerm := readFileState(t, "z_real/real.go").perm

	_, err := executeMovedBumpCaptured(t, "v0.2.0")
	require.NoError(t, err)
	linkInfo, lstatErr := os.Lstat("a_alias.go")
	require.NoError(t, lstatErr)
	require.NotZero(t, linkInfo.Mode()&fs.ModeSymlink)
	targetState := readFileState(t, "z_real/real.go")
	require.Equal(t, targetPerm, targetState.perm)
	require.Contains(t, string(targetState.data), movedFrameworkPath)
	assertNoTempCopiesInDir(t, ".")
	assertNoTempCopiesInDir(t, "z_real")
}

// isolateRecoveryTemp keeps recovery checks independent of other migrations on the host.
func isolateRecoveryTemp(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	t.Setenv("TMP", dir)
	t.Setenv("TEMP", dir)
	return dir
}

// recoveryDirs excludes unrelated work directories created by the Go commands.
func recoveryDirs(t *testing.T, temp string) []string {
	t.Helper()
	entries, err := os.ReadDir(temp)
	require.NoError(t, err)
	var dirs []string
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "golusoris-recovery-") {
			dirs = append(dirs, filepath.Join(temp, entry.Name()))
		}
	}
	return dirs
}

// TestBumpMoved_moduleRecoveryBeforeEdit stops the first writer to inspect the untouched module files.
//
//nolint:paralleltest // Mutates PATH, environment and process working directory.
func TestBumpMoved_moduleRecoveryBeforeEdit(t *testing.T) {
	requireGoTool(t)
	dir := setupConsumerModule(t, "")
	writeConsumerFile(t, dir, "go.sum", "original sum\n", 0o640)
	installGoHelperShim(t, "check-recovery")
	configureBumpEnv(t, "off", dir)
	temp := isolateRecoveryTemp(t)
	modBefore := readFileState(t, "go.mod")
	sumBefore := readFileState(t, "go.sum")
	before := readFileState(t, "main.go")

	_, err := executeMovedBumpCaptured(t, "v0.2.0")
	require.ErrorContains(t, err, "verified recovery before edit")
	assertFileStateEqual(t, "main.go", before)
	assertInterruptedRecovery(t, temp, err, modBefore, sumBefore, before)
}

// checkModuleRecovery runs in the shim so a late backup cannot pass the test.
func checkModuleRecovery(t *testing.T, args []string) {
	t.Helper()
	if !strings.HasPrefix(strings.Join(args, " "), "mod edit -droprequire=") {
		return
	}
	dirs := recoveryDirs(t, os.TempDir())
	require.Len(t, dirs, 1)
	originals := recoveryContents(t, dirs[0])
	for _, name := range []string{"go.mod", "go.sum"} {
		require.Contains(t, originals, string(readFileState(t, name).data))
	}
	t.Fatal("verified recovery before edit")
}

// recoveryContents checks permissions and reads the randomly named backups.
func recoveryContents(t *testing.T, dir string) []string {
	t.Helper()
	info, err := os.Stat(dir)
	require.NoError(t, err)
	if runtime.GOOS != "windows" {
		require.Equal(t, fs.FileMode(0o700), info.Mode().Perm())
	}
	entries, readErr := os.ReadDir(dir)
	require.NoError(t, readErr)
	originals := make([]string, 0, len(entries))
	for _, entry := range entries {
		state := readFileState(t, filepath.Join(dir, entry.Name()))
		if runtime.GOOS != "windows" {
			require.Equal(t, fs.FileMode(0o600), state.perm)
		}
		originals = append(originals, string(state.data))
	}
	return originals
}

// rewriteRecoverySource gives each source distinguishable bytes even when base names match.
func rewriteRecoverySource(t *testing.T, r *migrationRecovery, path, pkg string) recordedFileState {
	t.Helper()
	src := "package " + pkg + "\n\nimport _ \"" + legacyFrameworkPath + "\"\n"
	writeConsumerFile(t, filepath.Dir(path), filepath.Base(path), src, 0o640)
	before := readFileState(t, path)
	changed, err := rewriteOneModuleFile(path, map[string]string{legacyFrameworkPath: movedFrameworkPath}, r)
	require.NoError(t, err)
	require.True(t, changed)
	require.Contains(t, string(readFileState(t, path).data), movedFrameworkPath)
	return before
}

// TestBumpMoved_restoreFailureKeepsCopies covers blocked rename and missing parent without a second recovery write.
func TestBumpMoved_restoreFailureKeepsCopies(t *testing.T) {
	t.Parallel()
	root, resolveErr := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, resolveErr)
	r := migrationRecovery{dir: t.TempDir()}
	first := filepath.Join(root, "first.go")
	blocked := filepath.Join(root, "a", "source.go")
	missing := filepath.Join(root, "b", "source.go")
	before := rewriteRecoverySource(t, &r, first, "first")
	a := rewriteRecoverySource(t, &r, blocked, "a")
	b := rewriteRecoverySource(t, &r, missing, "b")
	require.Len(t, r.snapshots, 3)
	copyA, copyB := r.snapshots[1].recoveryPath, r.snapshots[2].recoveryPath
	require.NotEqual(t, copyA, copyB)
	require.Equal(t, a.data, readFileState(t, copyA).data)
	require.Equal(t, b.data, readFileState(t, copyB).data)

	require.NoError(t, os.Remove(blocked))
	require.NoError(t, os.MkdirAll(filepath.Join(blocked, "blocker"), 0o750))
	require.NoError(t, os.RemoveAll(filepath.Dir(missing)))
	stepErr := errors.New("step failed")
	err := r.finish(stepErr, io.Discard)
	require.ErrorIs(t, err, stepErr)
	require.ErrorContains(t, err, "restore "+blocked+" (recovery file: "+copyA+")")
	require.ErrorContains(t, err, "restore "+missing+" (recovery file: "+copyB+")")
	for path, want := range map[string][]byte{copyA: a.data, copyB: b.data} {
		require.Equal(t, r.dir, filepath.Dir(path))
		got := readFileState(t, path)
		require.Equal(t, want, got.data)
		if runtime.GOOS != "windows" {
			require.Equal(t, fs.FileMode(0o600), got.perm)
		}
	}
	assertFileStateEqual(t, first, before)
	assertNoTempCopiesInDir(t, filepath.Dir(blocked))
}

// TestBumpMoved_recoveryWriteFailure blocks the second backup after the first rename has succeeded.
func TestBumpMoved_recoveryWriteFailure(t *testing.T) {
	t.Parallel()
	dir, resolveErr := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, resolveErr)
	r := migrationRecovery{dir: t.TempDir()}
	first := filepath.Join(dir, "first.go")
	second := filepath.Join(dir, "second.go")
	before := rewriteRecoverySource(t, &r, first, "p")
	writeConsumerFile(t, dir, "second.go", string(before.data), 0o640)
	secondBefore := readFileState(t, second)

	backupDir := r.dir
	r.dir = filepath.Join(backupDir, "missing")
	renames := 0
	mapping := map[string]string{legacyFrameworkPath: movedFrameworkPath}
	changed, err := rewriteOneModuleFileWithRename(second, mapping, &r, func(from, to string) error {
		renames++
		require.NoError(t, os.Rename(from, to))
		return nil
	})
	r.dir = backupDir
	require.ErrorContains(t, err, "save recovery for "+second)
	require.False(t, changed)
	require.Zero(t, renames)
	require.Len(t, r.snapshots, 1)
	assertFileStateEqual(t, second, secondBefore)
	require.ErrorIs(t, r.finish(err, io.Discard), err)
	assertFileStateEqual(t, first, before)
	assertNoTempCopiesInDir(t, dir)
	require.NoDirExists(t, backupDir)
}

// TestBumpMoved_symlinkedGoMod allows a regular target through planning and migration.
//
//nolint:paralleltest // Mutates environment and process working directory.
func TestBumpMoved_symlinkedGoMod(t *testing.T) {
	requireGoTool(t)
	configureBumpEnv(t, setupMovedBumpProxy(t), setupConsumerModule(t, ""))
	require.NoError(t, os.Rename("go.mod", "real.mod"))
	if err := os.Symlink("real.mod", "go.mod"); err != nil {
		t.Skipf("system cannot create symlinks: %v", err)
	}
	_, err := executeMovedBumpCaptured(t, "v0.2.0")
	require.NoError(t, err)
	require.Contains(t, string(readFileState(t, "go.mod").data), movedFrameworkPath+" v0.2.0")
}

// TestBumpMoved_danglingGoSumRefused keeps the link and creates nothing: a rollback could not undo a go.sum that a go
// command writes through it.
//
//nolint:paralleltest // Mutates environment and process working directory.
func TestBumpMoved_danglingGoSumRefused(t *testing.T) {
	requireGoTool(t)
	configureBumpEnv(t, setupMovedBumpProxy(t), setupConsumerModule(t, ""))
	if err := os.Symlink("real.sum", "go.sum"); err != nil {
		t.Skipf("system cannot create symlinks: %v", err)
	}
	modBefore := readFileState(t, "go.mod")
	mainBefore := readFileState(t, "main.go")
	temp := isolateRecoveryTemp(t)

	_, err := executeMovedBumpCaptured(t, "v0.2.0")
	require.ErrorIs(t, err, errDanglingSymlink)
	require.ErrorContains(t, err, "go.sum")
	dest, linkErr := os.Readlink("go.sum")
	require.NoError(t, linkErr)
	require.Equal(t, "real.sum", dest)
	require.NoFileExists(t, "real.sum")
	assertFileStateEqual(t, "go.mod", modBefore)
	assertFileStateEqual(t, "main.go", mainBefore)
	left, readErr := os.ReadDir(temp)
	require.NoError(t, readErr)
	require.Empty(t, left)
}

// TestBumpMoved_restoreThroughSymlink guards against replacing the link itself during atomic restore.
func TestBumpMoved_restoreThroughSymlink(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	target := filepath.Join(dir, "real.mod")
	link := filepath.Join(dir, "go.mod")
	writeConsumerFile(t, dir, "real.mod", "original\n", 0o640)
	if err := os.Symlink("real.mod", link); err != nil {
		t.Skipf("system cannot create symlinks: %v", err)
	}
	before := readFileState(t, target)
	snap, err := captureFile(link, astx.MaxGoModSize, false)
	require.NoError(t, err)
	require.NoError(t, snap.saveRecovery(t.TempDir()))
	writeConsumerFile(t, dir, "real.mod", "changed\n", 0o600)
	require.NoError(t, restoreOneSnapshot(snap))
	dest, linkErr := os.Readlink(link)
	require.NoError(t, linkErr)
	require.Equal(t, "real.mod", dest)
	assertFileStateEqual(t, target, before)
}

// TestBumpMoved_cleanupFailure cannot let a cleanup warning undo a completed move.
func TestBumpMoved_cleanupFailure(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	r := migrationRecovery{dir: dir}
	path := filepath.Join(t.TempDir(), "source.go")
	rewriteRecoverySource(t, &r, path, "p")
	r.dir += string(filepath.Separator) + "." // RemoveAll refuses a trailing dot even for privileged users.
	var warnings strings.Builder
	require.NoError(t, r.finish(nil, &warnings))
	require.Contains(t, warnings.String(), r.dir)
	require.Contains(t, string(readFileState(t, path).data), movedFrameworkPath)
	stepErr := errors.New("step failed")
	err := r.finish(stepErr, io.Discard)
	require.ErrorIs(t, err, stepErr)
	require.ErrorContains(t, err, r.dir)
}

// assertNoTempCopiesInDir asserts dir contains no leftover .golusoris-bump-*.tmp temporary copy files.
func assertNoTempCopiesInDir(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	for _, entry := range entries {
		require.NotContains(t, entry.Name(), ".golusoris-bump-")
	}
}

// assertInterruptedRecovery checks both the warning and the retained originals.
func assertInterruptedRecovery(t *testing.T, temp string, err error, files ...recordedFileState) {
	t.Helper()
	dirs := recoveryDirs(t, temp)
	require.Len(t, dirs, 1)
	require.ErrorContains(t, err, dirs[0])
	require.ErrorContains(t, err, "a go process may still be running")
	require.ErrorContains(t, err, "compare go.mod and go.sum")
	originals := recoveryContents(t, dirs[0])
	for _, file := range files {
		require.Contains(t, originals, string(file.data))
	}
}

// TestBumpMoved_waitDelay preserves the originals when a descendant holds go get's output open.
//
//nolint:paralleltest // Mutates PATH, environment and process working directory.
func TestBumpMoved_waitDelay(t *testing.T) {
	for _, tt := range []struct {
		name     string
		mode     string
		exitCode int
	}{
		{name: "go get succeeds", mode: "wait-delay"},
		{name: "go get fails", mode: waitDelayFailMode, exitCode: waitDelayExitCode},
	} {
		t.Run(tt.name, func(t *testing.T) { checkWaitDelayRecovery(t, tt.mode, tt.exitCode) })
	}
}

// checkWaitDelayRecovery runs a move whose go get leaves a descendant behind and exits with exitCode.
func checkWaitDelayRecovery(t *testing.T, mode string, exitCode int) {
	t.Helper()
	requireGoTool(t)
	dir := setupConsumerModule(t, "")
	writeConsumerFile(t, dir, "go.sum", "original sum\n", 0o640)
	configureBumpEnv(t, "off", dir)
	installGoHelperShim(t, mode)
	temp := isolateRecoveryTemp(t)
	t.Cleanup(func() { stopGoDescendants(t) })
	modBefore := readFileState(t, "go.mod")
	sumBefore := readFileState(t, "go.sum")
	mainBefore := readFileState(t, "main.go")

	_, err := executeMovedBumpCaptured(t, "v0.2.0")
	require.ErrorIs(t, err, exec.ErrWaitDelay)
	var exitErr *exec.ExitError
	require.Equal(t, exitCode != 0, errors.As(err, &exitErr))
	if exitErr != nil {
		require.Equal(t, exitCode, exitErr.ExitCode())
	}
	require.ErrorContains(t, err, "go get "+movedFrameworkPath)
	assertFileStateEqual(t, "go.mod", modBefore)
	assertFileStateEqual(t, "go.sum", sumBefore)
	assertFileStateEqual(t, "main.go", mainBefore)
	assertInterruptedRecovery(t, temp, err, modBefore, sumBefore, mainBefore)
}

// TestBumpMoved_cancelDuringGoStepRestoresFiles verifies context cancellation during `go get` stops tidy and restores files.
//
//nolint:paralleltest // Mutates PATH, environment, and process working directory.
func TestBumpMoved_cancelDuringGoStepRestoresFiles(t *testing.T) {
	requireGoTool(t)
	proxyURL := setupMovedBumpProxy(t)
	consumerDir := setupMovedV2Consumer(t)
	logFile, startedFile := installBlockingGetGoShim(t)
	configureBumpEnv(t, proxyURL, consumerDir)
	temp := isolateRecoveryTemp(t)
	if runtime.GOOS == "windows" {
		// Cancellation kills cmd.exe, while the helper still holds the consumer directory.
		t.Cleanup(func() { stopBlockingGetGoShim(t, startedFile) })
	}

	modBefore := readFileState(t, "go.mod")
	mainBefore := readFileState(t, "main.go")
	testBefore := readFileState(t, "main_test.go")

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		if waitMarkerUntil(startedFile, 15*time.Second) {
			cancel()
		}
	}()

	err := bumpFramework(ctx, movedFrameworkPath, "v0.2.0")
	require.ErrorIs(t, err, context.Canceled)
	invocations := string(readFileState(t, logFile).data)
	require.Contains(t, invocations, "get github.com/plurano/golusoris@v0.2.0")
	require.NotContains(t, invocations, "mod tidy")
	assertFileStateEqual(t, "go.mod", modBefore)
	assertFileStateEqual(t, "main.go", mainBefore)
	assertFileStateEqual(t, "main_test.go", testBefore)
	require.NoFileExists(t, "go.sum")
	assertInterruptedRecovery(t, temp, err, modBefore, mainBefore, testBefore)
}

// TestBlockingGetGoShimCleanup uses a direct child so Unix can also verify the Windows cleanup protocol.
func TestBlockingGetGoShimCleanup(t *testing.T) {
	startedFile := filepath.Join(t.TempDir(), "get.started")
	stopBlockingGetGoShim(t, startedFile)
	t.Setenv("GOLUSORIS_TEST_GET_STARTED", startedFile)
	t.Setenv("GOLUSORIS_TEST_SHIM_MODE", "block-on-get")
	exe, err := os.Executable()
	require.NoError(t, err)
	child, err := os.StartProcess(exe, []string{exe, "-test.run=TestBumpStubGoHelperProcess", "--", "get"},
		&os.ProcAttr{Files: []*os.File{os.Stdin, os.Stdout, os.Stderr}})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, child.Release()) })
	t.Cleanup(func() { stopBlockingGetGoShim(t, startedFile) })
	waitForMarkerFile(t, startedFile, 15*time.Second)
	require.Equal(t, strconv.Itoa(child.Pid), string(readFileState(t, startedFile).data))
}

// stopBlockingGetGoShim opens the handle before requesting exit so cleanup can observe process termination.
func stopBlockingGetGoShim(t *testing.T, startedFile string) {
	t.Helper()
	data, err := os.ReadFile(startedFile)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	require.NoError(t, err)
	pid, err := strconv.Atoi(string(data))
	require.NoError(t, err)
	helper, err := os.FindProcess(pid)
	require.NoError(t, err)
	if renameErr := os.Rename(startedFile, startedFile+".stop"); renameErr != nil {
		require.NoError(t, errors.Join(renameErr, helper.Release()))
	}
	done := make(chan error, 1)
	go func() {
		state, waitErr := helper.Wait()
		if waitErr == nil && !state.Success() {
			waitErr = fmt.Errorf("go get shim: %s", state)
		}
		done <- waitErr
	}()
	select {
	case waitErr := <-done:
		require.NoError(t, waitErr)
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for go get shim %d to exit", pid)
	}
}

// installBlockingGetGoShim installs a `go` shim that records invocations and blocks on `go get`.
func installBlockingGetGoShim(t *testing.T) (string, string) {
	t.Helper()
	stateDir := t.TempDir()
	logFile := filepath.Join(stateDir, "invocations.log")
	startedFile := filepath.Join(stateDir, "get.started")
	require.NoError(t, os.WriteFile(logFile, nil, 0o600))
	installGoHelperShim(t, "block-on-get")
	t.Setenv("GOLUSORIS_TEST_GO_LOG", logFile)
	t.Setenv("GOLUSORIS_TEST_GET_STARTED", startedFile)
	return logFile, startedFile
}

// installGoHelperShim prepends a cross-platform `go` wrapper invoking TestBumpStubGoHelperProcess in mode.
func installGoHelperShim(t *testing.T, mode string) {
	t.Helper()
	realGo := realGoPath(t)
	shimDir := filepath.Join(t.TempDir(), "goshim")
	require.NoError(t, os.MkdirAll(shimDir, 0o750))
	helperBin, absErr := filepath.Abs(os.Args[0])
	require.NoError(t, absErr)

	if runtime.GOOS == "windows" {
		script := "@\"%GOLUSORIS_TEST_HELPER_BIN%\" -test.run=TestBumpStubGoHelperProcess -- %*\r\n"
		require.NoError(t, os.WriteFile(filepath.Join(shimDir, "go.bat"), []byte(script), 0o750))
	} else {
		script := "#!/bin/sh\nexec \"$GOLUSORIS_TEST_HELPER_BIN\" -test.run=TestBumpStubGoHelperProcess -- \"$@\"\n"
		require.NoError(t, os.WriteFile(filepath.Join(shimDir, "go"), []byte(script), 0o750))
	}
	t.Setenv("GOLUSORIS_TEST_REAL_GO", realGo)
	t.Setenv("GOLUSORIS_TEST_HELPER_BIN", helperBin)
	t.Setenv("GOLUSORIS_TEST_SHIM_MODE", mode)
	t.Setenv("PATH", shimDir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// waitForMarkerFile fails t if path does not appear within timeout.
func waitForMarkerFile(t *testing.T, path string, timeout time.Duration) {
	t.Helper()
	if !waitMarkerUntil(path, timeout) {
		t.Fatalf("timed out waiting for marker %s", path)
	}
}

// waitMarkerUntil polls until path exists or timeout elapses.
func waitMarkerUntil(path string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

const (
	// insideGoShimEnv marks processes below a go shim, so a shim that reaches itself stops instead of forking without end.
	insideGoShimEnv = "GOLUSORIS_TEST_INSIDE_SHIM"
	// goShimLoopExit is the exit code of a go shim that reached itself.
	goShimLoopExit = 97
)

// helperArgsSeparatorIndex returns the index of "--" in os.Args or -1 when not running as a helper subprocess.
func helperArgsSeparatorIndex() int {
	for idx, arg := range os.Args {
		if arg == "--" {
			return idx
		}
	}
	return -1
}

// TestBumpStubGoHelperProcess acts as a deterministic cross-platform `go` shim for moved-bump tests.
func TestBumpStubGoHelperProcess(t *testing.T) {
	t.Parallel()
	idx := helperArgsSeparatorIndex()
	if idx < 0 {
		return
	}
	if os.Getenv(insideGoShimEnv) != "" {
		_, _ = fmt.Fprintln(os.Stderr, "go shim called itself")
		os.Exit(goShimLoopExit)
	}
	goArgs := os.Args[idx+1:]
	appendGoShimInvocation(goArgs)
	dispatchGoHelperShimMode(t, os.Getenv("GOLUSORIS_TEST_SHIM_MODE"), goArgs)
	os.Exit(execRealGoFromShim(goArgs))
}

// dispatchGoHelperShimMode runs any mode-specific interception before delegating to real `go`.
func dispatchGoHelperShimMode(t *testing.T, mode string, goArgs []string) {
	t.Helper()
	switch mode {
	case "check-recovery":
		checkModuleRecovery(t, goArgs)
	case "wait-delay", waitDelayFailMode:
		delayGoGetOutput(t, goArgs)
	case "stdout-noise":
		if strings.HasPrefix(strings.Join(goArgs, " "), "mod edit -json") {
			_, _ = fmt.Fprintln(os.Stdout, os.Getenv("GOLUSORIS_TEST_STDOUT_NOISE"))
		}
	case "env-stdout":
		emitShimEnvStdout(goArgs)
	case "block-on-get":
		blockGoGetIfRequested(t, goArgs)
	}
}

// emitShimEnvStdout prints GOLUSORIS_TEST_ENV_STDOUT and exits 0 when the shim intercepts `go env`.
func emitShimEnvStdout(goArgs []string) {
	if len(goArgs) > 0 && goArgs[0] == "env" {
		_, _ = io.WriteString(os.Stdout, os.Getenv("GOLUSORIS_TEST_ENV_STDOUT"))
		os.Exit(0)
	}
}

// blockGoGetIfRequested blocks inside `go get` until the test signals completion.
func blockGoGetIfRequested(t *testing.T, goArgs []string) {
	t.Helper()
	if len(goArgs) > 0 && goArgs[0] == "get" {
		blockInGoGetShim(t)
		os.Exit(0)
	}
}

// waitDelayFailMode makes the shim's go get exit with waitDelayExitCode.
const (
	waitDelayFailMode = "wait-delay-fail"
	waitDelayExitCode = 7
)

// delayGoGetOutput changes go.sum, leaves a descendant holding the runner's pipe and exits.
func delayGoGetOutput(t *testing.T, args []string) {
	t.Helper()
	if len(args) == 0 || args[0] != "get" {
		return
	}
	require.NoError(t, os.WriteFile("go.sum", []byte("changed\n"), 0o600))
	runFakeGo(os.Getenv("GOLUSORIS_TEST_HELPER_BIN"), args)
	if os.Getenv("GOLUSORIS_TEST_SHIM_MODE") == waitDelayFailMode {
		os.Exit(waitDelayExitCode)
	}
	os.Exit(0)
}

// blockInGoGetShim publishes a complete PID before cancellation and bounds the lifetime of an orphaned helper.
func blockInGoGetShim(t *testing.T) {
	t.Helper()
	started := os.Getenv("GOLUSORIS_TEST_GET_STARTED")
	require.NotEmpty(t, started)
	require.NoError(t, os.WriteFile(started+".tmp", []byte(strconv.Itoa(os.Getpid())), 0o600))
	require.NoError(t, os.Rename(started+".tmp", started))
	waitForMarkerFile(t, started+".stop", 30*time.Second)
}

// appendGoShimInvocation appends goArgs as one line to GOLUSORIS_TEST_GO_LOG when configured.
func appendGoShimInvocation(goArgs []string) {
	logPath := os.Getenv("GOLUSORIS_TEST_GO_LOG")
	if logPath == "" {
		return
	}
	file, err := os.OpenFile(logPath, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintln(file, strings.Join(goArgs, " "))
	_ = file.Close()
}

// execRealGoFromShim runs GOLUSORIS_TEST_REAL_GO with goArgs and returns its process exit code.
func execRealGoFromShim(goArgs []string) int {
	cmd := exec.Command(os.Getenv("GOLUSORIS_TEST_REAL_GO"), goArgs...)
	cmd.Env = append(os.Environ(), insideGoShimEnv+"=1")
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	err := cmd.Run()
	if err == nil {
		return 0
	}
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		return exitErr.ExitCode()
	}
	return 1
}

// TestBumpMoved_nestedModuleFilesDoNotUseTheLimit verifies only the module's own files count against the file limit.
func TestBumpMoved_nestedModuleFilesDoNotUseTheLimit(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConsumerFile(t, dir, "a/go.mod", "module example.com/consumer/a\n", 0o640)
	for _, name := range []string{"a/one.go", "a/two.go", "a/sub/three.go", "own.go", "own_test.go"} {
		writeConsumerFile(t, dir, name, "package p\n", 0o640)
	}

	files, err := collectModuleGoFilesWithin(t.Context(), dir, 2)
	require.NoError(t, err)
	require.Equal(t, []string{filepath.Join(dir, "own.go"), filepath.Join(dir, "own_test.go")}, files)

	_, err = collectModuleGoFilesWithin(t.Context(), dir, 1)
	require.ErrorIs(t, err, astx.ErrTooManyFiles)
	require.Greater(t, maxWalkedGoFiles, astx.DefaultMaxFiles)
}

// TestDiscardTemp_reportsLeftoverFile verifies a temporary path that cannot be removed is named next to the cause.
func TestDiscardTemp_reportsLeftoverFile(t *testing.T) {
	t.Parallel()
	cause := errors.New("rewrite failed")
	dir := t.TempDir()

	removable := filepath.Join(dir, "removable")
	require.NoError(t, os.WriteFile(removable, []byte("x"), 0o600))
	require.Equal(t, cause, discardTemp(removable, cause))
	require.NoFileExists(t, removable)
	require.NoError(t, discardTemp(removable, nil), "a path that is already gone is not a leftover")

	stuck := filepath.Join(dir, "stuck")
	require.NoError(t, os.MkdirAll(filepath.Join(stuck, "child"), 0o700))
	err := discardTemp(stuck, cause)
	require.ErrorIs(t, err, cause)
	require.ErrorContains(t, err, stuck)
	require.ErrorContains(t, discardTemp(stuck, nil), stuck)
}
