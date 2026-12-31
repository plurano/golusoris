// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package twotier

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

// TestSetL1IfCurrentCallsAreBounded catches test calls that can stall under mutation.
func TestSetL1IfCurrentCallsAreBounded(t *testing.T) {
	t.Parallel()
	for _, source := range readBoundedWaitTestSources(t) {
		positions, err := unboundedFillCalls(source.name, source.data)
		require.NoError(t, err)
		for _, position := range positions {
			t.Errorf("cache/twotier: %s: setL1IfCurrent must be called directly inside a startL2LockOperation worker", position)
		}
	}
}

type boundedWaitTestSource struct {
	name string
	data []byte
}

// readBoundedWaitTestSources includes test files behind build tags in the source checks.
func readBoundedWaitTestSources(t *testing.T) []boundedWaitTestSource {
	t.Helper()
	return readTwoTierSources(t, "_test.go")
}

// readTwoTierSources reads every package file with the suffix, including files behind build tags.
func readTwoTierSources(t *testing.T, suffix string) []boundedWaitTestSource {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("cache/twotier: list sources: %v", err)
	}
	sources := make([]boundedWaitTestSource, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, suffix) {
			continue
		}
		data, readErr := os.ReadFile(name)
		if readErr != nil {
			t.Fatalf("cache/twotier: read source %s: %v", name, readErr)
		}
		sources = append(sources, boundedWaitTestSource{name: name, data: data})
	}
	return sources
}

// TestL2LockTestsArmWatchdog catches lock regression tests without a synchronous-call deadline.
func TestL2LockTestsArmWatchdog(t *testing.T) {
	t.Parallel()
	findings, err := missingL2LockWatchdogs(readBoundedWaitTestSources(t))
	require.NoError(t, err)
	for _, finding := range findings {
		t.Errorf("cache/twotier: %s: %s must start with armL2LockWatchdog after optional t.Parallel()", finding.position, finding.name)
	}
}

// TestL2StubHooksOnlyCallAllowedFunctions keeps test assertions off the stub's worker goroutine.
func TestL2StubHooksOnlyCallAllowedFunctions(t *testing.T) {
	t.Parallel()
	for _, source := range readBoundedWaitTestSources(t) {
		calls, err := disallowedL2HookCalls(source.name, source.data)
		require.NoError(t, err)
		for _, call := range calls {
			t.Errorf("cache/twotier: %s: L2 stub hook call to %s is outside the allow-list", call.position, call.callee)
		}
	}
}

// TestPackageSourcesCallNoPanicOrRecover keeps panic and recover out of the package and its tests; test workers stop with runtime.Goexit.
func TestPackageSourcesCallNoPanicOrRecover(t *testing.T) {
	t.Parallel()
	for _, source := range readTwoTierSources(t, ".go") {
		positions, err := panicRecoverCalls(source.name, source.data)
		require.NoError(t, err)
		for _, position := range positions {
			t.Errorf("cache/twotier: %s: panic and recover are not allowed in this package; stop test workers with runtime.Goexit", position)
		}
	}
}

// panicRecoverCalls reports calls to the panic and recover builtins; the predeclared linter rules out shadowed names.
func panicRecoverCalls(filename string, src []byte) ([]token.Position, error) {
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, filename, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, fmt.Errorf("cache/twotier: parse source %s: %w", filename, err)
	}
	var positions []token.Position
	ast.Inspect(file, func(node ast.Node) bool {
		call, isCall := node.(*ast.CallExpr)
		if !isCall {
			return true
		}
		if name, isIdent := ast.Unparen(call.Fun).(*ast.Ident); isIdent && (name.Name == "panic" || name.Name == "recover") {
			positions = append(positions, files.PositionFor(call.Pos(), false))
		}
		return true
	})
	return positions, nil
}

// TestPackageSourcesCallNoPanicOrRecoverFixtures plants calls in a deferred closure and a function body, and keeps lookalikes clean.
func TestPackageSourcesCallNoPanicOrRecoverFixtures(t *testing.T) {
	t.Parallel()
	const source = `package twotier
func planted() {
	defer func() { _ = recover() }()
	panic("planted")
}
func clean(s stub) {
	runtime.Goexit()
	s.panic()
	_ = "recover()"
}
`
	positions, err := panicRecoverCalls("fixture_test.go", []byte(source))
	require.NoError(t, err)
	require.Len(t, positions, 2)
	for i, line := range [...]int{3, 4} {
		require.Equal(t, "fixture_test.go", positions[i].Filename)
		require.Equal(t, line, positions[i].Line)
	}
	_, err = panicRecoverCalls("broken_test.go", []byte("package"))
	require.Error(t, err)
}

type l2HookCall struct {
	position token.Position
	callee   string
}

// disallowedL2HookCalls checks every matching hook body, including its nested callbacks.
func disallowedL2HookCalls(filename string, src []byte) ([]l2HookCall, error) {
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, filename, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, fmt.Errorf("cache/twotier: parse test source %s: %w", filename, err)
	}
	scan := l2HookScan{files: files, fields: l2StubHookFields(), checked: make(map[*ast.FuncLit]bool)}
	ast.Inspect(file, scan.visit)
	return scan.calls, nil
}

// l2StubHookFields names the func fields of the L2 test stubs so a new hook field is checked without a guard edit.
func l2StubHookFields() map[string]bool {
	fields := make(map[string]bool)
	for _, stub := range [...]reflect.Type{reflect.TypeFor[stubL2](), reflect.TypeFor[hookedNoneL2]()} {
		for field := range stub.Fields() {
			if field.Type.Kind() == reflect.Func {
				fields[field.Name] = true
			}
		}
	}
	return fields
}

type l2HookScan struct {
	files   *token.FileSet
	fields  map[string]bool
	checked map[*ast.FuncLit]bool
	calls   []l2HookCall
}

// visit finds hook literals by stub signature or by the stub field they are assigned to.
func (s *l2HookScan) visit(node ast.Node) bool {
	switch hook := node.(type) {
	case *ast.AssignStmt:
		s.checkAssignedHooks(hook)
	case *ast.KeyValueExpr:
		if field, ok := hook.Key.(*ast.Ident); ok && s.fields[field.Name] {
			s.checkHookExpr(hook.Value)
		}
	case *ast.FuncLit:
		if isL2StubHookType(hook.Type) {
			s.check(hook)
		}
		return !s.checked[hook]
	}
	return true
}

// checkAssignedHooks pairs each stub hook field target with its assigned value.
func (s *l2HookScan) checkAssignedHooks(assign *ast.AssignStmt) {
	if len(assign.Lhs) != len(assign.Rhs) {
		return
	}
	for i, target := range assign.Lhs {
		if field, ok := ast.Unparen(target).(*ast.SelectorExpr); ok && s.fields[field.Sel.Name] {
			s.checkHookExpr(assign.Rhs[i])
		}
	}
}

// checkHookExpr checks a hook value only when it is an inline literal.
func (s *l2HookScan) checkHookExpr(value ast.Expr) {
	if hook, ok := ast.Unparen(value).(*ast.FuncLit); ok {
		s.check(hook)
	}
}

// check records each call outside the allow-list in one hook body once.
func (s *l2HookScan) check(hook *ast.FuncLit) {
	if s.checked[hook] {
		return
	}
	s.checked[hook] = true
	ast.Inspect(hook.Body, func(child ast.Node) bool {
		if call, called := child.(*ast.CallExpr); called {
			callee := types.ExprString(ast.Unparen(call.Fun))
			if !isAllowedL2HookCall(callee) {
				s.calls = append(s.calls, l2HookCall{position: s.files.PositionFor(call.Pos(), false), callee: callee})
			}
		}
		return true
	})
}

// isL2StubHookType matches the stub signature with grouped, separate, or unnamed parameters.
func isL2StubHookType(signature *ast.FuncType) bool {
	var parameters [3]ast.Expr
	if signature.Params.NumFields() != len(parameters) || signature.Results.NumFields() != 0 {
		return false
	}
	index := 0
	for _, field := range signature.Params.List {
		for range max(1, len(field.Names)) {
			parameters[index] = ast.Unparen(field.Type)
			index++
		}
	}
	value, isArrayType := parameters[2].(*ast.ArrayType)
	return types.ExprString(parameters[0]) == "string" && types.ExprString(parameters[1]) == "string" &&
		isArrayType && value.Len == nil && types.ExprString(ast.Unparen(value.Elt)) == "byte"
}

// isAllowedL2HookCall limits the hook to the calls the current stubs need.
func isAllowedL2HookCall(callee string) bool {
	switch callee {
	case "tryStaleL1Install", "exitOnce.Do", "string", "signal", "fillHook", "signalGet", "signalOld", "match",
		"ctx.Done", "ctx.Err", "time.Now":
		return true
	default:
		return false
	}
}

type l2LockWatchdogFinding struct {
	position token.Position
	name     string
}

// missingL2LockWatchdogs reports tests that reach a lock worker without arming a watchdog.
func missingL2LockWatchdogs(sources []boundedWaitTestSource) ([]l2LockWatchdogFinding, error) {
	files := token.NewFileSet()
	decls, err := l2LockTestDecls(files, sources)
	if err != nil {
		return nil, err
	}
	helpers := l2LockHelpers(decls)
	var findings []l2LockWatchdogFinding
	for _, decl := range decls {
		if strings.HasPrefix(decl.Name.Name, "Test") && callsL2LockHelper(decl.Body, helpers) && !startsWithL2LockWatchdog(decl.Body.List) {
			findings = append(findings, l2LockWatchdogFinding{position: files.PositionFor(decl.Pos(), false), name: decl.Name.Name})
		}
	}
	return findings, nil
}

// l2LockTestDecls gathers function bodies before resolving calls across test files.
func l2LockTestDecls(files *token.FileSet, sources []boundedWaitTestSource) ([]*ast.FuncDecl, error) {
	var decls []*ast.FuncDecl
	for _, source := range sources {
		file, err := parser.ParseFile(files, source.name, source.data, parser.SkipObjectResolution)
		if err != nil {
			return nil, fmt.Errorf("cache/twotier: parse test source %s: %w", source.name, err)
		}
		for _, decl := range file.Decls {
			if function, ok := decl.(*ast.FuncDecl); ok && function.Body != nil {
				decls = append(decls, function)
			}
		}
	}
	return decls, nil
}

// l2LockHelpers propagates worker reachability until a pass adds no helpers.
func l2LockHelpers(decls []*ast.FuncDecl) map[string]bool {
	helpers := map[string]bool{"startL2LockOperation": true}
	for range decls {
		added := false
		for _, decl := range decls {
			name := decl.Name.Name
			if helpers[name] || strings.HasPrefix(name, "Test") || !callsL2LockHelper(decl.Body, helpers) {
				continue
			}
			helpers[name] = true
			added = true
		}
		if !added {
			break
		}
	}
	return helpers
}

// callsL2LockHelper checks calls inside a function body, including its subtest literals.
func callsL2LockHelper(body *ast.BlockStmt, helpers map[string]bool) bool {
	found := false
	ast.Inspect(body, func(node ast.Node) bool {
		if call, ok := node.(*ast.CallExpr); ok {
			found = helpers[l2LockCalleeName(call.Fun)]
		}
		return !found
	})
	return found
}

// l2LockCalleeName names a called function or method, looking through one explicit generic instantiation.
func l2LockCalleeName(fun ast.Expr) string {
	callee := ast.Unparen(fun)
	switch generic := callee.(type) {
	case *ast.IndexExpr:
		callee = ast.Unparen(generic.X)
	case *ast.IndexListExpr:
		callee = ast.Unparen(generic.X)
	}
	switch named := callee.(type) {
	case *ast.Ident:
		return named.Name
	case *ast.SelectorExpr:
		return named.Sel.Name
	default:
		return ""
	}
}

// startsWithL2LockWatchdog accepts a watchdog call before setup starts.
func startsWithL2LockWatchdog(statements []ast.Stmt) bool {
	if len(statements) > 0 && isL2LockParallelCall(statements[0]) {
		statements = statements[1:]
	}
	if len(statements) == 0 {
		return false
	}
	callee := statementCallee(statements[0])
	name, ok := callee.(*ast.Ident)
	return ok && name.Name == "armL2LockWatchdog"
}

// isL2LockParallelCall recognizes the optional leading t.Parallel statement.
func isL2LockParallelCall(statement ast.Stmt) bool {
	selector, ok := statementCallee(statement).(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != "Parallel" {
		return false
	}
	receiver, named := ast.Unparen(selector.X).(*ast.Ident)
	return named && receiver.Name == "t"
}

// statementCallee extracts the callee of a standalone call statement.
func statementCallee(statement ast.Stmt) ast.Expr {
	expression, ok := statement.(*ast.ExprStmt)
	if !ok {
		return nil
	}
	call, called := ast.Unparen(expression.X).(*ast.CallExpr)
	if !called {
		return nil
	}
	return ast.Unparen(call.Fun)
}

// unboundedFillCalls finds fill references without a direct call inside a bounded worker.
func unboundedFillCalls(filename string, src []byte) ([]token.Position, error) {
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, filename, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, fmt.Errorf("cache/twotier: parse test source %s: %w", filename, err)
	}
	var positions []token.Position
	ast.PreorderStack(file, nil, func(node ast.Node, ancestors []ast.Node) bool {
		selector, ok := node.(*ast.SelectorExpr)
		if ok && selector.Sel.Name == "setL1IfCurrent" && !boundedFillSelector(selector, ancestors) {
			positions = append(positions, files.PositionFor(selector.Pos(), false))
		}
		return true
	})
	return positions, nil
}

// boundedFillSelector requires a direct call to the selector inside the worker.
func boundedFillSelector(selector *ast.SelectorExpr, ancestors []ast.Node) bool {
	for i, ancestor := range slices.Backward(ancestors) {
		if _, parens := ancestor.(*ast.ParenExpr); parens {
			continue
		}
		if !isDirectFillCall(selector, ancestor) {
			return false
		}
		return insideL2LockWorker(ancestors[:i])
	}
	return false
}

// isDirectFillCall excludes method values and selectors passed as arguments.
func isDirectFillCall(selector *ast.SelectorExpr, parent ast.Node) bool {
	call, ok := parent.(*ast.CallExpr)
	return ok && ast.Unparen(call.Fun) == selector
}

// insideL2LockWorker accepts synchronous calls in the nearest worker's run literal.
func insideL2LockWorker(ancestors []ast.Node) bool {
	for i, ancestor := range slices.Backward(ancestors) {
		switch node := ancestor.(type) {
		case *ast.ExprStmt, *ast.BlockStmt, *ast.CommClause, *ast.SelectStmt:
		case *ast.FuncLit:
			return isL2LockWorkerRun(node, ancestors[:i])
		default:
			return false
		}
	}
	return false
}

// isL2LockWorkerRun requires an inline run argument and a synchronous worker start.
func isL2LockWorkerRun(run *ast.FuncLit, ancestors []ast.Node) bool {
	const runArgIndex = 2
	for i := len(ancestors) - 1; i > 0; i-- {
		if _, parens := ancestors[i].(*ast.ParenExpr); parens {
			continue
		}
		call, ok := ancestors[i].(*ast.CallExpr)
		if !ok || len(call.Args) <= runArgIndex || ast.Unparen(call.Args[runArgIndex]) != run {
			return false
		}
		callee, named := ast.Unparen(call.Fun).(*ast.Ident)
		return named && callee.Name == "startL2LockOperation" && isSynchronousWorkerStart(ancestors[:i])
	}
	return false
}

// isSynchronousWorkerStart follows only the statement and subtest forms that own bounded workers.
func isSynchronousWorkerStart(ancestors []ast.Node) bool {
	for i := len(ancestors) - 1; i >= 0; i-- {
		switch node := ancestors[i].(type) {
		case *ast.BlockStmt, *ast.ExprStmt, *ast.AssignStmt, *ast.ReturnStmt, *ast.IfStmt, *ast.ForStmt,
			*ast.RangeStmt, *ast.CaseClause, *ast.SwitchStmt:
		case *ast.FuncDecl:
			return i+1 < len(ancestors) && ancestors[i+1] == node.Body
		case *ast.FuncLit:
			if i < 2 || !isSubtestRunLiteral(node, ancestors[:i]) {
				return false
			}
			i--
		default:
			return false
		}
	}
	return false
}

// isSubtestRunLiteral requires a direct Run call on a resolved *testing.T parameter.
func isSubtestRunLiteral(run *ast.FuncLit, ancestors []ast.Node) bool {
	call, ok := ancestors[len(ancestors)-1].(*ast.CallExpr)
	if !ok || len(call.Args) != 2 || call.Args[1] != run {
		return false
	}
	statement, standalone := ancestors[len(ancestors)-2].(*ast.ExprStmt)
	if !standalone || statement.X != call {
		return false
	}
	selector, selected := call.Fun.(*ast.SelectorExpr)
	if !selected || selector.Sel.Name != "Run" {
		return false
	}
	receiver, named := selector.X.(*ast.Ident)
	return named && receiver.Name != "_" && isTestingRunReceiver(receiver, ancestors[:len(ancestors)-2])
}

// isTestingRunReceiver resolves the parameter and its type qualifier at their respective use sites.
func isTestingRunReceiver(receiver *ast.Ident, ancestors []ast.Node) bool {
	binding, outer := subtestBinding(receiver, ancestors)
	parameter, ok := binding.(*ast.Field)
	if !ok {
		return false
	}
	pointer, isPointer := ast.Unparen(parameter.Type).(*ast.StarExpr)
	if !isPointer {
		return false
	}
	selector, selected := ast.Unparen(pointer.X).(*ast.SelectorExpr)
	if !selected || selector.Sel.Name != "T" {
		return false
	}
	qualifier, named := selector.X.(*ast.Ident)
	if !named {
		return false
	}
	importScope, _ := subtestBinding(qualifier, outer)
	file, atFile := importScope.(*ast.File)
	return atFile && importsTestingAs(file, qualifier.Name)
}

// subtestBinding walks inward-to-outward without the parser's deprecated object resolver.
func subtestBinding(name *ast.Ident, ancestors []ast.Node) (ast.Node, []ast.Node) {
	for i, ancestor := range slices.Backward(ancestors) {
		var signature *ast.FuncType
		switch scope := ancestor.(type) {
		case *ast.FuncDecl:
			if scope.Recv != nil || scope.Type.TypeParams != nil {
				return nil, nil
			}
			signature = scope.Type
		case *ast.FuncLit:
			signature = scope.Type
		case *ast.File:
			return scope, nil
		default:
			if runNameShadowed(scope, name) {
				return nil, nil
			}
			continue
		}
		if parameter := runFieldNamed(signature.Params, name.Name); parameter != nil {
			return parameter, ancestors[:i]
		}
		if runFieldNamed(signature.Results, name.Name) != nil {
			return nil, nil
		}
	}
	return nil, nil
}

func runFieldNamed(fields *ast.FieldList, name string) *ast.Field {
	if fields == nil {
		return nil
	}
	for _, field := range fields.List {
		if hasRunName(field.Names, name) {
			return field
		}
	}
	return nil
}

func importsTestingAs(file *ast.File, name string) bool {
	for _, spec := range file.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil || path != "testing" {
			continue
		}
		importName := "testing"
		if spec.Name != nil {
			importName = spec.Name.Name
		}
		if importName == name {
			return true
		}
	}
	return false
}

// runNameShadowed checks binders in the statement forms allowed to own a worker.
func runNameShadowed(scope ast.Node, name *ast.Ident) bool {
	switch node := scope.(type) {
	case *ast.BlockStmt:
		return runNameDeclaredBefore(node.List, name)
	case *ast.CaseClause:
		return runNameDeclaredBefore(node.Body, name)
	case *ast.IfStmt:
		return declaresRunName(node.Init, name.Name)
	case *ast.ForStmt:
		return declaresRunName(node.Init, name.Name)
	case *ast.SwitchStmt:
		return declaresRunName(node.Init, name.Name)
	case *ast.RangeStmt:
		return node.Tok == token.DEFINE && (isRunName(node.Key, name.Name) || isRunName(node.Value, name.Name))
	default:
		return false
	}
}

func runNameDeclaredBefore(statements []ast.Stmt, name *ast.Ident) bool {
	for _, statement := range statements {
		if statement.End() > name.Pos() {
			break
		}
		if declaresRunName(statement, name.Name) {
			return true
		}
	}
	return false
}

func declaresRunName(statement ast.Stmt, name string) bool {
	switch node := statement.(type) {
	case *ast.AssignStmt:
		return node.Tok == token.DEFINE && slices.ContainsFunc(node.Lhs, func(expr ast.Expr) bool { return isRunName(expr, name) })
	case *ast.DeclStmt:
		declaration, ok := node.Decl.(*ast.GenDecl)
		return !ok || slices.ContainsFunc(declaration.Specs, func(spec ast.Spec) bool { return runSpecHasName(spec, name) })
	case *ast.LabeledStmt:
		return true // A label can wrap a declaration in this block.
	default:
		return false
	}
}

func runSpecHasName(spec ast.Spec, name string) bool {
	switch node := spec.(type) {
	case *ast.ValueSpec:
		return hasRunName(node.Names, name)
	case *ast.TypeSpec:
		return node.Name.Name == name
	default:
		return true
	}
}

func hasRunName(idents []*ast.Ident, name string) bool {
	return slices.ContainsFunc(idents, func(ident *ast.Ident) bool { return ident.Name == name })
}

func isRunName(expr ast.Expr, name string) bool {
	ident, named := expr.(*ast.Ident)
	return named && ident.Name == name
}

// TestSetL1IfCurrentCallsAreBoundedFixtures accepts worker calls and flags escaping calls.
func TestSetL1IfCurrentCallsAreBoundedFixtures(t *testing.T) {
	t.Parallel()
	const planted = `package twotier
func test() {
	stub.beforeWrite = func() {
		view.setL1IfCurrent("n:a", 1, epoch)
	}
}
`
	const release = `package twotier
func test() {
	startL2LockOperation(t, func() {
		view.setL1IfCurrent("n:a", 1, epoch)
	}, run)
}
`
	const nestedRelease = `package twotier
func test() {
	startL2LockOperation(t, nil, func() error {
		startL2LockOperation(t, func() {
			view.setL1IfCurrent("n:a", 1, epoch)
		}, run)
		return nil
	})
}
`
	const nestedCallback = `package twotier
func test() {
	startL2LockOperation(t, nil, func() error {
		t.Cleanup(func() {
			view.setL1IfCurrent("n:a", 1, epoch)
		})
		return nil
	})
}
`
	const goStatement = `package twotier
func test() {
	startL2LockOperation(t, nil, func() error {
		go view.setL1IfCurrent("n:a", 1, epoch)
		return nil
	})
}
`
	requireBoundedFillCallFixture(t)
	requireUnboundedFillCall(t, "planted_test.go", planted, 4)
	requireUnboundedFillCall(t, "release_test.go", release, 4)
	requireUnboundedFillCall(t, "nested_release_test.go", nestedRelease, 5)
	requireUnboundedFillCall(t, "nested_callback_test.go", nestedCallback, 5)
	requireUnboundedFillCall(t, "go_statement_test.go", goStatement, 4)
}

// TestSetL1IfCurrentCallsAreBoundedWorkerFixtures catches detached starts and method values.
func TestSetL1IfCurrentCallsAreBoundedWorkerFixtures(t *testing.T) {
	t.Parallel()
	const goStart = `package twotier
func test() {
	go startL2LockOperation(t, nil, func() error {
		view.setL1IfCurrent("n:a", 1, epoch)
		return nil
	})
}
`
	const deferStart = `package twotier
func test() {
	defer startL2LockOperation(t, nil, func() error {
		view.setL1IfCurrent("n:a", 1, epoch)
		return nil
	})
}
`
	const methodValue = `package twotier
func test() {
	startL2LockOperation(t, nil, func() error {
		install := view.setL1IfCurrent
		install("n:a", 1, epoch)
		return nil
	})
}
`
	requireUnboundedFillCall(t, "go_start_test.go", goStart, 4)
	requireUnboundedFillCall(t, "defer_start_test.go", deferStart, 4)
	requireUnboundedFillCall(t, "method_value_test.go", methodValue, 4)
}

// TestSetL1IfCurrentCallsAreBoundedWrappedWorkerFixtures rejects starts hidden in detached closures.
func TestSetL1IfCurrentCallsAreBoundedWrappedWorkerFixtures(t *testing.T) {
	t.Parallel()
	const goWrapper = `package twotier
func test() {
	go func() {
		startL2LockOperation(t, release, func() error {
			view.setL1IfCurrent("n:a", 1, epoch)
			return nil
		})
	}()
}
`
	const deferWrapper = `package twotier
func test() {
	defer func() {
		startL2LockOperation(t, release, func() error {
			view.setL1IfCurrent("n:a", 1, epoch)
			return nil
		})
	}()
}
`
	const closureWrapper = `package twotier
func test() {
	start := func() {
		startL2LockOperation(t, release, func() error {
			view.setL1IfCurrent("n:a", 1, epoch)
			return nil
		})
	}
	start()
}
`
	cases := [...]struct{ name, source string }{
		{"goWrapper", goWrapper},
		{"deferWrapper", deferWrapper},
		{"closureWrapper", closureWrapper},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(subtest *testing.T) {
			subtest.Parallel()
			requireUnboundedFillCall(subtest, tc.name+"_test.go", tc.source, 5)
		})
	}
}

func TestSetL1IfCurrentCallsAreBoundedSubtestFixtures(t *testing.T) {
	t.Parallel()
	const detached = `package twotier
import "testing"
type detachedRunner struct{}
func (detachedRunner) Run(_ string, run func(*testing.T)) { go run(nil) }
func test(t detachedRunner) {
	t.Run("detached", func(row *testing.T) {
		startL2LockOperation(row, nil, func() error {
			view.setL1IfCurrent("n:a", 1, epoch)
			return nil
		})
	})
}
`
	const shadowed = `package twotier
import "testing"
func test(t *testing.T) {
	{
		t := detachedRunner{}
		t.Run("shadowed", func(row *testing.T) {
			startL2LockOperation(row, nil, func() error {
				view.setL1IfCurrent("n:a", 1, epoch)
				return nil
			})
		})
	}
}
`
	const fakeTesting = `package twotier
import "example.invalid/testing"
func test(t *testing.T) {
	t.Run("foreign", func(row *testing.T) {
		startL2LockOperation(row, nil, func() error {
			view.setL1IfCurrent("n:a", 1, epoch)
			return nil
		})
	})
}
`
	requireUnboundedFillCall(t, "detached_subtest_test.go", detached, 8)
	requireUnboundedFillCall(t, "shadowed_subtest_test.go", shadowed, 8)
	requireUnboundedFillCall(t, "fake_testing_subtest_test.go", fakeTesting, 6)
}

func TestSetL1IfCurrentCallsAreBoundedNestedSubtestFixtures(t *testing.T) {
	t.Parallel()
	const shadowed = `package twotier
import "testing"
func test(root *testing.T) {
	root.Run("outer", func(row *testing.T) {
		if row := (detachedRunner{}); enabled {
			row.Run("detached", func(child *testing.T) {
				startL2LockOperation(child, nil, func() error {
					view.setL1IfCurrent("n:a", 1, epoch)
					return nil
				})
			})
		}
	})
}
`
	const detachedOuter = `package twotier
import "testing"
func test(t detachedRunner) {
	t.Run("detached", func(row *testing.T) {
		row.Run("nested", func(child *testing.T) {
			startL2LockOperation(child, nil, func() error {
				view.setL1IfCurrent("n:a", 1, epoch)
				return nil
			})
		})
	})
}
`
	requireUnboundedFillCall(t, "nested_shadowed_subtest_test.go", shadowed, 8)
	requireUnboundedFillCall(t, "nested_detached_subtest_test.go", detachedOuter, 7)
}

// requireBoundedFillCallFixture checks that the worker's synchronous run call is accepted.
func requireBoundedFillCallFixture(t *testing.T) {
	t.Helper()
	const subtest = `package twotier
import "testing"
func test(root *testing.T) {
	for _, tc := range cases {
		root.Run(tc.name, func(row *testing.T) {
			row.Run("nested", func(child *testing.T) {
				startL2LockOperation(child, nil, func() error {
					view.setL1IfCurrent("n:a", 1, epoch)
					return nil
				})
			})
		})
	}
}
`
	const selectCase = `package twotier
func test() {
	install := startL2LockOperation(t, nil, func() error {
		select {
		case <-requested:
			(view.setL1IfCurrent)("n:a", 1, epoch)
		case <-ctx.Done():
		}
		return nil
	})
}
`
	for _, source := range [...]string{subtest, selectCase} {
		positions, err := unboundedFillCalls("clean_test.go", []byte(source))
		require.NoError(t, err)
		require.Empty(t, positions)
	}
}

// requireUnboundedFillCall checks that the fixture reports only the planted call.
func requireUnboundedFillCall(t *testing.T, filename, src string, line int) {
	t.Helper()
	positions, err := unboundedFillCalls(filename, []byte(src))
	require.NoError(t, err)
	require.Len(t, positions, 1, filename)
	require.Equal(t, filename, positions[0].Filename)
	require.Equal(t, line, positions[0].Line)
}

// TestL2LockTestsArmWatchdogFixtures covers direct and transitive calls across test files.
func TestL2LockTestsArmWatchdogFixtures(t *testing.T) {
	t.Parallel()
	const planted = `package twotier
func TestPlanted(t *testing.T) {
	startL2LockOperation(t, nil, run)
}
`
	const helperPlanted = `package twotier
func TestHelperPlanted(t *testing.T) {
	helper(t)
}
func helper(t *testing.T) {
	workerHelper(t)
}
`
	const genericPlanted = `package twotier
func TestGenericPlanted(t *testing.T) {
	runLockCase[int](t)
}
func TestGenericPairPlanted(t *testing.T) {
	cases.runPairCase[int, string](t)
}
`
	const clean = `package twotier
func TestClean(t *testing.T) {
	t.Parallel()
	armL2LockWatchdog(t)
	startL2LockOperation(t, nil, run)
}
func workerHelper(t *testing.T) {
	startL2LockOperation(t, nil, run)
}
func runLockCase[V any](t *testing.T) {
	startL2LockOperation(t, nil, run)
}
func runPairCase[K, V any](t *testing.T) {
	workerHelper(t)
}
`
	findings, err := missingL2LockWatchdogs([]boundedWaitTestSource{
		{name: "planted_test.go", data: []byte(planted)},
		{name: "helper_planted_test.go", data: []byte(helperPlanted)},
		{name: "generic_planted_test.go", data: []byte(genericPlanted)},
		{name: "clean_test.go", data: []byte(clean)},
	})
	require.NoError(t, err)
	want := [...]struct{ position, name string }{
		{"planted_test.go:2:1", "TestPlanted"},
		{"helper_planted_test.go:2:1", "TestHelperPlanted"},
		{"generic_planted_test.go:2:1", "TestGenericPlanted"},
		{"generic_planted_test.go:5:1", "TestGenericPairPlanted"},
	}
	require.Len(t, findings, len(want))
	for i, finding := range findings {
		require.Equal(t, want[i].position, finding.position.String())
		require.Equal(t, want[i].name, finding.name)
	}
}

// TestL2StubHooksOnlyCallAllowedFunctionsFixtures plants direct and nested test failures.
func TestL2StubHooksOnlyCallAllowedFunctionsFixtures(t *testing.T) {
	t.Parallel()
	const source = `package twotier
func test() {
	stub.beforeWrite = func(op, key string, _ []byte) {
		waitL2LockSignal(t, done, "worker stalled")
	}
	stub.afterWrite = func(string, string, []byte) {
		exitOnce.Do(func() { t.Fatal("worker failed") })
	}
	hook := func(op string, key string, _ []byte) {
		signal()
		<-blocked
	}
	stub.ctxWait = func(ctx context.Context, op, key string) error {
		t.Fatal("worker failed")
		return nil
	}
	held.ctxWait = func(ctx context.Context, op, key string) error {
		if !match(op, key) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-release:
			return nil
		}
	}
	failing := &stubL2{beforeGet: func(string) error {
		require.Fail(t, "worker failed")
		return nil
	}}
}
`
	calls, err := disallowedL2HookCalls("fixture_test.go", []byte(source))
	require.NoError(t, err)
	want := [...]struct {
		line   int
		callee string
	}{{4, "waitL2LockSignal"}, {7, "t.Fatal"}, {14, "t.Fatal"}, {29, "require.Fail"}}
	require.Len(t, calls, len(want))
	for i, call := range calls {
		require.Equal(t, "fixture_test.go", call.position.Filename)
		require.Equal(t, want[i].line, call.position.Line)
		require.Equal(t, want[i].callee, call.callee)
	}
}

// TestL2LockWatchdogExpires verifies that expiry names the blocked test and includes its stacks.
func TestL2LockWatchdogExpires(t *testing.T) {
	t.Parallel()
	t.Run("blocked", func(subtest *testing.T) {
		subtest.Parallel()
		expired := make(chan string, 1)
		armL2LockWatchdogFor(subtest, 10*time.Millisecond, func(message string) { expired <- message })
		select {
		case message := <-expired:
			require.Contains(subtest, message, subtest.Name())
			require.Contains(subtest, message, "still running after")
			require.Contains(subtest, message, "goroutine ")
		case <-time.After(l2LockTimeout):
			subtest.Fatal("cache/twotier: watchdog did not expire")
		}
	})
}

// l2LockWatchdogQuiet is the bubble time a stopped watchdog must stay silent, far past its 1 s deadline.
const l2LockWatchdogQuiet = time.Hour

// TestL2LockWatchdogStopsAtCleanup proves a completed test cannot trigger expiry.
// The bubble clock holds while the test body runs, so a scheduler stall cannot fire the watchdog before cleanup.
func TestL2LockWatchdogStopsAtCleanup(t *testing.T) {
	t.Parallel()
	expired := make(chan string, 1)
	synctest.Test(t, func(bubble *testing.T) {
		// Cleanups run last-in first-out, so this wait starts after the watchdog's timer.Stop.
		bubble.Cleanup(func() { time.Sleep(l2LockWatchdogQuiet) })
		armL2LockWatchdogFor(bubble, time.Second, func(message string) { expired <- message })
	})
	select {
	case message := <-expired:
		t.Fatalf("cache/twotier: watchdog expired after cleanup: %s", message)
	default:
	}
}
