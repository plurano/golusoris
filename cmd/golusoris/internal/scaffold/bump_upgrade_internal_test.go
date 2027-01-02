// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package scaffold

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/golusoris/golusoris/internal/scaffold"
)

const fakeGoHelper = "GOLUSORIS_BUMP_TEST_BINARY"

// TestMain lets the test binary stand in for go and its stdout-holding descendant on every platform.
func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == "hold-stdout" {
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	if strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe") == "go" {
		runFakeGo(os.Getenv(fakeGoHelper), os.Args[1:])
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// runFakeGo logs every invocation and leaves stdout open only after go get.
func runFakeGo(exe string, args []string) {
	log, err := os.OpenFile("calls.log", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		panic(err)
	}
	if _, err = fmt.Fprintln(log, strings.Join(args, " ")); err != nil {
		panic(err)
	}
	if err = log.Close(); err != nil {
		panic(err)
	}
	if len(args) == 0 || args[0] != "get" {
		return
	}

	// Use the original image outside the fixture so Windows can remove the fake go after Kill.
	holder, err := os.StartProcess(exe, []string{exe, "hold-stdout"}, &os.ProcAttr{
		Dir:   filepath.Dir(exe),
		Files: []*os.File{os.Stdin, os.Stdout, os.Stderr},
	})
	if err != nil {
		panic(err)
	}
	if err = os.WriteFile(strconv.Itoa(holder.Pid)+".pid", nil, 0o600); err != nil {
		_ = holder.Kill()
		panic(err)
	}
	if err = holder.Release(); err != nil {
		panic(err)
	}
}

// stopGoDescendants ends every recorded holder even if a regression runs go get twice.
func stopGoDescendants(t *testing.T) {
	t.Helper()
	files, err := filepath.Glob("*.pid")
	require.NoError(t, err)
	require.NotEmpty(t, files)
	for _, file := range files {
		pid, parseErr := strconv.Atoi(strings.TrimSuffix(file, ".pid"))
		require.NoError(t, parseErr)
		holder, findErr := os.FindProcess(pid)
		require.NoError(t, findErr)
		require.NoError(t, holder.Kill())
		require.NoError(t, holder.Release())
	}
}

//nolint:paralleltest // Mutates environment and process working directory.
func TestBump_positive(t *testing.T) {
	requireGoTool(t)
	proxyURL := setupBumpProxy(t)
	consumerDir := setupConsumerModule(t, "")
	configureBumpEnv(t, proxyURL, consumerDir)

	err := executeBump(t, "v0.2.0")
	require.NoError(t, err)
	assertBumpedToV020(t)
}

//nolint:paralleltest // Mutates environment and process working directory.
func TestBump_boundaryNormalize(t *testing.T) {
	requireGoTool(t)
	proxyURL := setupBumpProxy(t)
	consumerDir := setupConsumerModule(t, "")
	configureBumpEnv(t, proxyURL, consumerDir)

	err := executeBump(t, "0.2.0")
	require.NoError(t, err)
	assertBumpedToV020(t)
}

//nolint:paralleltest // Mutates environment and process working directory.
func TestBump_boundaryLatest(t *testing.T) {
	requireGoTool(t)
	proxyURL := setupBumpProxy(t)
	consumerDir := setupConsumerModule(t, "")
	configureBumpEnv(t, proxyURL, consumerDir)

	err := executeBump(t, "latest")
	require.NoError(t, err)
	assertBumpedToV020(t)
}

//nolint:paralleltest // Mutates environment and process working directory.
func TestBump_negativeMissingVersion(t *testing.T) {
	requireGoTool(t)
	proxyURL := setupBumpProxy(t)
	consumerDir := setupConsumerModule(t, "")
	configureBumpEnv(t, proxyURL, consumerDir)

	initialMod, err := os.ReadFile("go.mod")
	require.NoError(t, err)

	err = executeBump(t, "v0.9.9")
	require.Error(t, err)
	require.ErrorContains(t, err, "go get github.com/golusoris/golusoris@v0.9.9")
	require.ErrorContains(t, err, "\ngo: ", "the output of go get must reach the user")

	currentMod, err := os.ReadFile("go.mod")
	require.NoError(t, err)
	require.Equal(t, initialMod, currentMod)
	require.Contains(t, string(currentMod), "github.com/golusoris/golusoris v0.1.0")
}

//nolint:paralleltest // Mutates environment and process working directory.
func TestBump_negativeTidyFailure(t *testing.T) {
	requireGoTool(t)
	proxyURL := setupBumpProxy(t)
	consumerDir := setupConsumerModule(t, "github.com/golusoris/golusoris/missing")
	configureBumpEnv(t, proxyURL, consumerDir)

	err := executeBump(t, "v0.2.0")
	require.Error(t, err)
	require.ErrorContains(t, err, "go mod tidy")
}

// TestBumpGetWaitDelay verifies that incomplete go get output stops bump before tidy.
//
//nolint:paralleltest // Mutates environment and process working directory.
func TestBumpGetWaitDelay(t *testing.T) {
	useFakeGo(t, os.Getenv("PATH"))
	t.Cleanup(func() { stopGoDescendants(t) })

	err := executeBump(t, "v0.2.0")

	require.ErrorIs(t, err, exec.ErrWaitDelay)
	require.ErrorContains(t, err, "go get github.com/golusoris/golusoris@v0.2.0")
	calls, err := os.ReadFile("calls.log")
	require.NoError(t, err)
	require.Equal(t, "get github.com/golusoris/golusoris@v0.2.0\n", string(calls))
}

// TestBumpWithoutGitStopsBeforeGoGet verifies that a missing git fails the command before go runs.
//
//nolint:paralleltest // Mutates environment and process working directory.
func TestBumpWithoutGitStopsBeforeGoGet(t *testing.T) {
	useFakeGo(t, "")

	err := executeBump(t, "v0.2.0")

	require.ErrorIs(t, err, exec.ErrNotFound)
	require.ErrorContains(t, err, "git")
	require.NoFileExists(t, "calls.log")
}

// useFakeGo puts the test binary first on PATH as go, followed by rest, and enters an empty directory.
func useFakeGo(t *testing.T, rest string) {
	t.Helper()
	exe, err := os.Executable()
	require.NoError(t, err)
	image, err := os.ReadFile(exe)
	require.NoError(t, err)
	binDir := t.TempDir()
	name := "go"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	fakeGo := filepath.Join(binDir, name)
	require.NoError(t, os.WriteFile(fakeGo, image, 0o700))
	path := binDir
	if rest != "" {
		path += string(os.PathListSeparator) + rest
	}
	t.Setenv("PATH", path)
	t.Setenv(fakeGoHelper, exe)
	t.Chdir(t.TempDir())
	resolved, err := exec.LookPath("go")
	require.NoError(t, err)
	require.Equal(t, fakeGo, resolved)
}

func requireGoTool(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go executable not found on PATH")
	}
}

type proxyModuleRelease struct {
	version string
	files   map[string]string
}

// setupBumpProxy publishes old-path framework releases into a temporary file-based GOPROXY.
func setupBumpProxy(t *testing.T) string {
	t.Helper()
	proxyDir, proxyURL := newFileProxyDir(t)
	publishProxyModule(
		t,
		proxyDir,
		"github.com/golusoris/golusoris",
		proxyModuleRelease{
			version: "v0.1.0",
			files:   map[string]string{"golusoris.go": "package golusoris\n\nconst Version = \"v0.1.0\"\n"},
		},
		proxyModuleRelease{
			version: "v0.2.0",
			files:   map[string]string{"golusoris.go": "package golusoris\n\nconst Version = \"v0.2.0\"\n"},
		},
	)
	return proxyURL
}

// newFileProxyDir creates an empty file-based GOPROXY directory and returns its path and file:// URL.
func newFileProxyDir(t *testing.T) (string, string) {
	t.Helper()
	proxyDir := filepath.Join(t.TempDir(), "proxy")
	require.NoError(t, os.MkdirAll(proxyDir, 0o750))
	slashPath := filepath.ToSlash(proxyDir)
	if !strings.HasPrefix(slashPath, "/") {
		slashPath = "/" + slashPath
	}
	return proxyDir, (&url.URL{Scheme: "file", Path: slashPath}).String()
}

// publishProxyModule writes a module's @v/{list,info,mod,zip} artifacts into proxyDir.
func publishProxyModule(t *testing.T, proxyDir, modulePath string, releases ...proxyModuleRelease) {
	t.Helper()
	modDir := filepath.Join(proxyDir, filepath.FromSlash(modulePath), "@v")
	require.NoError(t, os.MkdirAll(modDir, 0o750))

	versions := make([]string, 0, len(releases))
	for _, rel := range releases {
		versions = append(versions, rel.version)
		info := `{"Version":"` + rel.version + `","Time":"2026-01-01T00:00:00Z"}` + "\n"
		require.NoError(t, os.WriteFile(filepath.Join(modDir, rel.version+".info"), []byte(info), 0o600))
		modContent := rel.files["go.mod"]
		if modContent == "" {
			modContent = "module " + modulePath + "\n\ngo 1.22\n"
		}
		require.NoError(t, os.WriteFile(filepath.Join(modDir, rel.version+".mod"), []byte(modContent), 0o600))
		zipBytes, zipErr := createModuleZip(modulePath, rel.version, modContent, rel.files)
		require.NoError(t, zipErr)
		require.NoError(t, os.WriteFile(filepath.Join(modDir, rel.version+".zip"), zipBytes, 0o600))
	}
	require.NoError(t, os.WriteFile(filepath.Join(modDir, "list"), []byte(strings.Join(versions, "\n")+"\n"), 0o600))
}

// createModuleZip packages go.mod and module files under modulePath@version/ in a module zip archive.
func createModuleZip(modulePath, version, modContent string, files map[string]string) ([]byte, error) {
	buf := new(bytes.Buffer)
	zw := zip.NewWriter(buf)
	prefix := modulePath + "@" + version + "/"
	if err := writeZipEntry(zw, prefix+"go.mod", modContent); err != nil {
		return nil, err
	}
	for _, relPath := range slices.Sorted(maps.Keys(files)) {
		if relPath == "go.mod" {
			continue
		}
		if writeErr := writeZipEntry(zw, prefix+relPath, files[relPath]); writeErr != nil {
			return nil, writeErr
		}
	}
	if closeErr := zw.Close(); closeErr != nil {
		return nil, closeErr
	}
	return buf.Bytes(), nil
}

// writeZipEntry writes a single text entry into zw.
func writeZipEntry(zw *zip.Writer, name, content string) error {
	w, err := zw.Create(name)
	if err != nil {
		return err
	}
	_, err = w.Write([]byte(content))
	return err
}

func setupConsumerModule(t *testing.T, extraImport string) string {
	t.Helper()
	consumerDir := filepath.Join(t.TempDir(), "consumer")
	require.NoError(t, os.MkdirAll(consumerDir, 0o750))

	modContent := "module example.com/consumer\n\ngo 1.22\n\nrequire github.com/golusoris/golusoris v0.1.0\n"
	require.NoError(t, os.WriteFile(filepath.Join(consumerDir, "go.mod"), []byte(modContent), 0o600))

	mainContent := "package main\n\nimport (\n\t\"fmt\"\n\n\t\"github.com/golusoris/golusoris\"\n"
	if extraImport != "" {
		mainContent += "\t_ \"" + extraImport + "\"\n"
	}
	mainContent += ")\n\nfunc main() {\n\tfmt.Println(golusoris.Version)\n}\n"
	require.NoError(t, os.WriteFile(filepath.Join(consumerDir, "main.go"), []byte(mainContent), 0o600))
	return consumerDir
}

func configureBumpEnv(t *testing.T, proxyURL, consumerDir string) {
	t.Helper()
	modCache := filepath.Join(t.TempDir(), "modcache")
	t.Setenv("GOPROXY", proxyURL)
	t.Setenv("GOFLAGS", "-mod=mod -modcacherw")
	t.Setenv("GOMODCACHE", modCache)
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GONOSUMDB", "")
	t.Setenv("GOPRIVATE", "")
	t.Setenv("GOTOOLCHAIN", "local")
	t.Setenv("GOWORK", "off")
	t.Chdir(consumerDir)
}

// newBumpRunner builds the shared runner from the environment the test has set up so far.
func newBumpRunner(t *testing.T) *scaffold.Runner {
	t.Helper()
	runner, err := scaffold.NewRunner(t.Context())
	require.NoError(t, err)
	return runner
}

func executeBump(t *testing.T, version string) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	cmd := BumpCmd()
	cmd.SetContext(ctx)
	return bumpGolusoris(cmd, version)
}

func assertBumpedToV020(t *testing.T) {
	t.Helper()
	modData, err := os.ReadFile("go.mod")
	require.NoError(t, err)
	require.Contains(t, string(modData), "github.com/golusoris/golusoris v0.2.0")

	sumData, err := os.ReadFile("go.sum")
	require.NoError(t, err)
	sumStr := string(sumData)
	require.Contains(t, sumStr, "github.com/golusoris/golusoris v0.2.0 h1:")
	require.Contains(t, sumStr, "github.com/golusoris/golusoris v0.2.0/go.mod h1:")
}

// TestCommandErrorKeepsBumpWording verifies the runner prefix never reaches the user's message.
func TestCommandErrorKeepsBumpWording(t *testing.T) {
	t.Parallel()
	cause := errors.New("exit status 1")
	for _, tt := range []struct {
		name        string
		err         error
		diagnostics string
		want        string
	}{
		{name: "wrapped with output", err: fmt.Errorf("scaffold: run go: %w", cause), diagnostics: "no such module", want: "go get x: exit status 1\nno such module"},
		{name: "wrapped without output", err: fmt.Errorf("scaffold: run go: %w", cause), want: "go get x: exit status 1"},
		{name: "not wrapped", err: cause, diagnostics: "text", want: "go get x: exit status 1\ntext"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := commandError("go get x", tt.err, tt.diagnostics)
			require.EqualError(t, err, tt.want)
			require.ErrorIs(t, err, cause)
		})
	}
}
