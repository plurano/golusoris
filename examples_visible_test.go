// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package golusoris_test

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/doc"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// hiddenExamples returns the example names that go doc and pkg.go.dev drop,
// such as an example named after a variable.
func hiddenExamples(fset *token.FileSet, files []*ast.File) ([]string, error) {
	var tests []*ast.File
	for _, file := range files {
		if strings.HasSuffix(fset.File(file.FileStart).Name(), "_test.go") {
			tests = append(tests, file)
		}
	}
	all := doc.Examples(tests...)
	if len(all) == 0 {
		return nil, nil
	}
	pkg, err := doc.NewFromFiles(fset, files, "example.test/pkg")
	if err != nil {
		return nil, fmt.Errorf("examples: read package docs: %w", err)
	}
	shown := slices.Clone(pkg.Examples)
	funcs := slices.Clone(pkg.Funcs)
	for _, typ := range pkg.Types {
		shown = append(shown, typ.Examples...)
		funcs = append(funcs, typ.Funcs...)
		funcs = append(funcs, typ.Methods...)
	}
	for _, fn := range funcs {
		shown = append(shown, fn.Examples...)
	}
	var hidden []string
	for _, example := range all {
		if !slices.ContainsFunc(shown, func(s *doc.Example) bool { return s.Name == example.Name }) {
			hidden = append(hidden, "Example"+example.Name)
		}
	}
	return hidden, nil
}

// goTestDirs lists the directories below root that hold Go test files.
func goTestDirs(root string) ([]string, error) {
	var dirs []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := entry.Name()
		if entry.IsDir() && path != root && (name[0] == '.' || name == "testdata" || name == "node_modules") {
			return filepath.SkipDir
		}
		if dir := filepath.Dir(path); strings.HasSuffix(name, "_test.go") && !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("examples: walk %s: %w", root, err)
	}
	return dirs, nil
}

// parseGoFiles reads the Go files selected by the current build context.
func parseGoFiles(t *testing.T, fset *token.FileSet, dir string) []*ast.File {
	t.Helper()
	names, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	files := make([]*ast.File, 0, len(names))
	for _, name := range names {
		match, matchErr := build.Default.MatchFile(dir, filepath.Base(name))
		if matchErr != nil {
			t.Fatalf("match %s: %v", name, matchErr)
		}
		if !match {
			continue
		}
		file, parseErr := parser.ParseFile(fset, name, nil, parser.ParseComments)
		if parseErr != nil {
			t.Fatal(parseErr)
		}
		files = append(files, file)
	}
	return files
}

// TestExamplesAppearInPackageDocs fails when go doc would leave out an example of this module.
func TestExamplesAppearInPackageDocs(t *testing.T) {
	t.Parallel()
	dirs, err := goTestDirs(".")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(dirs, filepath.Join("db", "pgx")) {
		t.Fatalf("walk found %d directories without db/pgx", len(dirs))
	}
	for _, dir := range dirs {
		fset := token.NewFileSet()
		files := parseGoFiles(t, fset, dir)
		hidden, err := hiddenExamples(fset, files)
		if err != nil {
			t.Fatalf("%s: %v", dir, err)
		}
		if len(hidden) > 0 {
			t.Errorf("%s: go doc hides %v; name a package example Example or Example_suffix", dir, hidden)
		}
	}
}

// TestHiddenExamples plants examples with and without a documented target.
func TestHiddenExamples(t *testing.T) {
	t.Parallel()
	const source = "package p\n\nvar Module = 1\n\nfunc Do() {}\n\ntype T struct{}\n\nfunc (T) Run() {}\n"
	tests := map[string]string{
		"Example":         "",
		"Example_core":    "",
		"ExampleDo":       "",
		"ExampleDo_twice": "",
		"ExampleT":        "",
		"ExampleT_Run":    "",
		"ExampleModule":   "ExampleModule",
		"ExampleGone":     "ExampleGone",
	}
	for name, want := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fset := token.NewFileSet()
			files := make([]*ast.File, 0, 2)
			for path, text := range map[string]string{
				"p.go":      source,
				"p_test.go": "package p_test\n\nfunc " + name + "() {\n\t// Output:\n}\n",
			} {
				file, err := parser.ParseFile(fset, path, text, parser.ParseComments)
				if err != nil {
					t.Fatal(err)
				}
				files = append(files, file)
			}
			hidden, err := hiddenExamples(fset, files)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(hidden, ","); got != want {
				t.Errorf("hidden = %q, want %q", got, want)
			}
		})
	}
}

// TestExcludedTarget checks that an inactive declaration cannot expose an example.
func TestExcludedTarget(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for name, src := range map[string]string{
		"active.go":   "package p\nfunc Visible() {}\n",
		"inactive.go": "//go:build hiddenexample && !hiddenexample\n\npackage p\nfunc Gone() {}\n",
		"doc_test.go": "package p\nfunc ExampleGone() {}\nfunc ExampleVisible() {}\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	fset := token.NewFileSet()
	got, err := hiddenExamples(fset, parseGoFiles(t, fset, dir))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"ExampleGone"}) {
		t.Fatalf("hidden examples = %v, want [ExampleGone]", got)
	}
}
