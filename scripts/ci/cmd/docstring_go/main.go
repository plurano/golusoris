// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

// Command docstring_go reports each Go function's span, doc comment and
// cyclomatic complexity for scripts/ci/docstring_coverage_policy.py.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"
)

const (
	maxBytes         = 8 << 20
	maxFuncs         = 65536
	maxReceiverDepth = 8
)

var (
	errInputBound = errors.New("docstring_go: input exceeds byte bound")
	errFuncBound  = errors.New("docstring_go: function count bound exceeded")
)

// JSON keys are the Python policy protocol; rename on both sides together.
type function struct {
	Name       string `json:"name"`
	DocLine    int    `json:"doc_line"`
	Line       int    `json:"line"`
	End        int    `json:"end"`
	Doc        bool   `json:"doc"`
	Complexity int    `json:"complexity"`
}

type response struct {
	Funcs     []function `json:"funcs"`
	Generated bool       `json:"generated"`
	Error     string     `json:"error"`
	Line      int        `json:"line"`
}

// analyze parses one Go source file; a syntax error is a response, not a failure.
func analyze(data []byte) (response, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "input.go", data, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		return parseFailure(err), nil
	}
	if ast.IsGenerated(file) {
		return response{Funcs: []function{}, Generated: true}, nil
	}
	funcs := make([]function, 0, len(file.Decls))
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		if len(funcs) == maxFuncs {
			return response{}, errFuncBound
		}
		funcs = append(funcs, describe(fset, fn))
	}
	return response{Funcs: funcs}, nil
}

// parseFailure reports the first syntax error with its line.
func parseFailure(err error) response {
	var list scanner.ErrorList
	if errors.As(err, &list) && len(list) > 0 {
		return response{Funcs: []function{}, Error: list[0].Msg, Line: list[0].Pos.Line}
	}
	return response{Funcs: []function{}, Error: err.Error(), Line: 1}
}

// describe records one function's physical span; Doc.Text drops directives such as //go:noinline.
func describe(fset *token.FileSet, fn *ast.FuncDecl) function {
	line := fset.PositionFor(fn.Pos(), false).Line
	docLine := line
	if fn.Doc != nil {
		docLine = fset.PositionFor(fn.Doc.Pos(), false).Line
	}
	return function{
		Name:       funcName(fn),
		DocLine:    docLine,
		Line:       line,
		End:        fset.PositionFor(fn.End(), false).Line,
		Doc:        fn.Doc != nil && strings.TrimSpace(fn.Doc.Text()) != "",
		Complexity: complexity(fn),
	}
}

// funcName prefixes a method with its receiver type name.
func funcName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return fn.Name.Name
	}
	return receiverType(fn.Recv.List[0].Type) + "." + fn.Name.Name
}

// receiverType unwraps pointer, parenthesis and type-parameter forms down to the type name.
func receiverType(expr ast.Expr) string {
	for range maxReceiverDepth {
		switch typed := expr.(type) {
		case *ast.Ident:
			return typed.Name
		case *ast.StarExpr:
			expr = typed.X
		case *ast.ParenExpr:
			expr = typed.X
		case *ast.IndexExpr:
			expr = typed.X
		case *ast.IndexListExpr:
			expr = typed.X
		default:
			return "?"
		}
	}
	return "?"
}

// complexity follows gocyclo: 1 plus each if, for, range, non-default case or
// comm clause, and && or || in the body, function literals included.
func complexity(fn *ast.FuncDecl) int {
	total := 1
	if fn.Body == nil {
		return total
	}
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		total += nodeCost(node)
		return true
	})
	return total
}

// nodeCost is the complexity one AST node adds.
func nodeCost(node ast.Node) int {
	switch typed := node.(type) {
	case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt:
		return 1
	case *ast.CaseClause:
		if typed.List != nil {
			return 1
		}
	case *ast.CommClause:
		if typed.Comm != nil {
			return 1
		}
	case *ast.BinaryExpr:
		if typed.Op == token.LAND || typed.Op == token.LOR {
			return 1
		}
	}
	return 0
}

// run reads one bounded source file and writes its JSON response.
func run(ctx context.Context, in io.Reader, out io.Writer) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("docstring_go: input context: %w", err)
	}
	data, err := io.ReadAll(io.LimitReader(in, maxBytes+1))
	if err != nil {
		return fmt.Errorf("docstring_go: read input: %w", err)
	}
	if len(data) > maxBytes {
		return errInputBound
	}
	result, err := analyze(data)
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return fmt.Errorf("docstring_go: output context: %w", err)
	}
	if err = json.NewEncoder(out).Encode(result); err != nil {
		return fmt.Errorf("docstring_go: encode result: %w", err)
	}
	return nil
}

// exitCode runs with all defers settled before main calls os.Exit.
func exitCode(logger *slog.Logger) int {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	stop := context.AfterFunc(ctx, func() {
		if err := errors.Join(os.Stdin.Close(), os.Stdout.Close()); err != nil {
			logger.Error("docstring_go: close timed out I/O", "error", err)
		}
	})
	defer stop()
	if err := run(ctx, os.Stdin, os.Stdout); err != nil {
		logger.Error("docstring_go", "error", err)
		return 3
	}
	return 0
}

func main() {
	os.Exit(exitCode(slog.New(slog.NewTextHandler(os.Stderr, nil))))
}
