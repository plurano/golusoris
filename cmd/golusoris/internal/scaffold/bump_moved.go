// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package scaffold

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/golusoris/golusoris/core/astx"
	"github.com/golusoris/golusoris/internal/scaffold"
)

const (
	// legacyFrameworkPath is the prior framework module path for moved framework modules.
	legacyFrameworkPath = "github.com/golusoris/golusoris"

	// destinationFrameworkPath is the new framework module path for moved framework modules.
	destinationFrameworkPath = "github.com/plurano/golusoris"

	// maxGoSumSize bounds a go.sum snapshot read (16 MiB).
	maxGoSumSize int64 = 16 << 20

	// maxGoModJSONBytes bounds `go mod edit -json` output, which is larger than the go.mod it describes.
	maxGoModJSONBytes = 8 << 20

	// maxSymlinkHops bounds iterative symlink traversal when evaluating a dangling symlink chain.
	maxSymlinkHops = 40

	// maxWalkedGoFiles bounds the whole walk; nested-module files count here, not against the module's own limit.
	maxWalkedGoFiles = 20 * astx.DefaultMaxFiles

	// movedMigrationTimeout bounds the whole migration across all Go commands.
	movedMigrationTimeout = 20 * time.Minute

	// tempRewritePattern names same-directory temporary copies so neither `go` nor astx.Walk treats them as Go sources.
	tempRewritePattern = ".golusoris-bump-*.tmp"

	// untouchedMigrationNotice lists surfaces that moved-module migration leaves untouched.
	untouchedMigrationNotice = "Not touched: go:generate lines, linker flags, vendor, testdata, nested modules."
)

var (
	// errManualReplace marks a replace directive on a moved module path that requires manual editing.
	errManualReplace = errors.New("must be changed by hand")

	// errSymlinkOutsideModule marks a Go source symlink resolving outside the current module.
	errSymlinkOutsideModule = errors.New("symlink points outside module")

	// errNonRegularSource marks a source or module file that cannot be read safely.
	errNonRegularSource = errors.New("source entry is not a regular file")

	// errDanglingSymlink marks an optional module file whose symlink target does not exist.
	errDanglingSymlink = errors.New("symlink target does not exist")

	// errUnsafeGoFlags stops a run whose GOFLAGS can change how this migration runs.
	errUnsafeGoFlags = errors.New("GOFLAGS has a flag that can change how the migration runs")

	// errInvalidGoEnvJSON marks `go env` JSON stdout that is not one JSON object with a string GOFLAGS key.
	errInvalidGoEnvJSON = errors.New("expected single go env JSON object with string GOFLAGS key")

	// errInvalidGoModJSON marks `go mod edit -json` stdout that is not one JSON object with a Module key.
	errInvalidGoModJSON = errors.New("expected single go.mod JSON object with Module key")

	// errTooManySymlinkHops marks a dangling symlink chain exceeding maxSymlinkHops.
	errTooManySymlinkHops = errors.New("too many symlink hops")
)

type goModEditJSON struct {
	Module  goModModule    `json:"module"`
	Replace []goModReplace `json:"replace"`
	Tool    []goModTool    `json:"tool"`
}

type goModModule struct {
	Path string `json:"path"`
}

type goModTool struct {
	Path string `json:"path"`
}

type goModReplace struct {
	Old goModVersion `json:"old"`
	New goModVersion `json:"new"`
}

type goModVersion struct {
	Path    string `json:"path"`
	Version string `json:"version"`
}

type movedRequirement struct {
	oldPath  string
	newPath  string
	indirect bool
}

type migrationRecovery struct {
	dir       string
	snapshots []fileSnapshot
	goStarted bool // a go command that may write module files was reached
}

type fileSnapshot struct {
	path         string
	recoveryPath string
	data         []byte
	perm         fs.FileMode
	existed      bool
}

type moduleFileCollector struct {
	root          string
	canonicalRoot string
	dirHasGoMod   map[string]bool
	files         []string
	limit         int
}

type movedMigrationPlan struct {
	frameworkPath string
	version       string
	mainModule    string
	moved         []movedRequirement
	tools         []goModTool
	files         []string
	rewriteMap    map[string]string
}

// migrateMovedModule rewrites moved imports and requirements when frameworkPath is within destinationFrameworkPath.
func migrateMovedModule(ctx context.Context, runner *scaffold.Runner, frameworkPath, version string) (bool, error) {
	if !isMovedFrameworkPath(frameworkPath) {
		return false, nil
	}
	boundedCtx, cancel := context.WithTimeout(ctx, movedMigrationTimeout)
	defer cancel()

	mainModule, moved, err := readMovedRequirements("go.mod")
	if err != nil {
		return false, err
	}
	if len(moved) == 0 {
		return false, nil
	}
	plan, planErr := prepareMovedMigration(boundedCtx, runner, frameworkPath, version, mainModule, moved)
	if planErr != nil {
		return false, planErr
	}

	dir, dirErr := os.MkdirTemp("", "golusoris-recovery-*")
	if dirErr != nil {
		return false, fmt.Errorf("scaffold: create recovery directory: %w", dirErr)
	}
	recovery := migrationRecovery{dir: dir}
	rewritten, stepErr := applyMovedMigration(boundedCtx, runner, plan, &recovery)
	if finishErr := recovery.finish(stepErr, os.Stderr); finishErr != nil {
		return false, finishErr
	}

	fmt.Printf("Rewrote moved imports in %d file(s).\n", rewritten)
	fmt.Println(untouchedMigrationNotice)
	return true, nil
}

// prepareMovedMigration validates go.mod directives and module source files before any file mutation.
func prepareMovedMigration(
	ctx context.Context,
	runner *scaffold.Runner,
	frameworkPath, version, mainModule string,
	moved []movedRequirement,
) (movedMigrationPlan, error) {
	if err := checkMigrationGoFlags(ctx, runner); err != nil {
		return movedMigrationPlan{}, err
	}
	directives, inspectErr := inspectGoMod(ctx, runner)
	if inspectErr != nil {
		return movedMigrationPlan{}, inspectErr
	}
	if replaceErr := checkMovedReplaces(directives); replaceErr != nil {
		return movedMigrationPlan{}, replaceErr
	}
	files, filesErr := collectModuleGoFiles(ctx, ".")
	if filesErr != nil {
		return movedMigrationPlan{}, filesErr
	}
	return movedMigrationPlan{
		frameworkPath: frameworkPath,
		version:       version,
		mainModule:    mainModule,
		moved:         moved,
		tools:         directives.Tool,
		files:         files,
		rewriteMap:    buildImportRewriteMap(mainModule, moved),
	}, nil
}

// allowedMigrationGoFlags lists harmless GOFLAGS names; an unknown flag may redirect files or output.
var allowedMigrationGoFlags = map[string]struct{}{
	"a":             {},
	"asan":          {},
	"asmflags":      {},
	"buildmode":     {},
	"buildvcs":      {},
	"compiler":      {},
	"count":         {},
	"cover":         {},
	"covermode":     {},
	"coverpkg":      {},
	"failfast":      {},
	"gccgoflags":    {},
	"gcflags":       {},
	"installsuffix": {},
	"ldflags":       {},
	"linkshared":    {},
	"mod":           {},
	"modcacherw":    {},
	"msan":          {},
	"p":             {},
	"parallel":      {},
	"pgo":           {},
	"race":          {},
	"short":         {},
	"shuffle":       {},
	"tags":          {},
	"timeout":       {},
	"toolexec":      {},
	"trimpath":      {},
	"v":             {},
	"vet":           {},
	"work":          {},
	"x":             {},
}

// checkMigrationGoFlags refuses effective GOFLAGS entries outside allowedMigrationGoFlags, including go env -w defaults.
func checkMigrationGoFlags(ctx context.Context, runner *scaffold.Runner) error {
	raw, stderr, err := runner.RunStdout(ctx, scaffold.Command{
		Name: "go",
		Args: []string{"env", "-json=true", "-changed=false", "-u=false", "-w=false", "GOFLAGS"},
	})
	if err != nil {
		return fmt.Errorf(
			"scaffold: read GOFLAGS: %w",
			commandError("go env -json=true -changed=false -u=false -w=false GOFLAGS", err, stderr),
		)
	}
	flags, decodeErr := decodeGoFlagsJSON(raw)
	if decodeErr != nil {
		return decodeErr
	}
	if name := unsafeGoFlag(flags); name != "" {
		return fmt.Errorf("scaffold: migrate module paths: %w: unset %s and run again", errUnsafeGoFlags, name)
	}
	return nil
}

// decodeGoFlagsJSON decodes `go env -json` stdout and requires a string GOFLAGS entry.
func decodeGoFlagsJSON(raw string) (string, error) {
	var fields map[string]*string
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		return "", fmt.Errorf("scaffold: decode go env json: %w", err)
	}
	flags, hasGoFlags := fields["GOFLAGS"]
	if !hasGoFlags || flags == nil {
		return "", fmt.Errorf("scaffold: decode go env json: %w", errInvalidGoEnvJSON)
	}
	return *flags, nil
}

// unsafeGoFlag returns the first disallowed GOFLAGS flag (normalized to one leading dash) or "GOFLAGS" on syntax errors.
// It follows cmd/go's quoted.Split rules: only leading quotes delimit an entry.
func unsafeGoFlag(flags string) string {
	for range len(flags) {
		flags = strings.TrimLeft(flags, " \t\r\n")
		if flags == "" {
			return ""
		}
		entry, rest, ok := nextGoFlagEntry(flags)
		if !ok {
			return "GOFLAGS"
		}
		flags = rest
		if bad := disallowedGoFlagEntry(entry); bad != "" {
			return bad
		}
	}
	return ""
}

// nextGoFlagEntry splits one GOFLAGS entry using cmd/go quoted.Split rules and reports false on an unfinished quote.
func nextGoFlagEntry(flags string) (string, string, bool) {
	if flags[0] == '"' || flags[0] == '\'' {
		return strings.Cut(flags[1:], flags[:1])
	}
	if end := strings.IndexAny(flags, " \t\r\n"); end >= 0 {
		return flags[:end], flags[end+1:], true
	}
	return flags, "", true
}

// disallowedGoFlagEntry returns "" when entry names an allow-listed -flag or --flag, or the refusal target to unset.
func disallowedGoFlagEntry(entry string) string {
	rawName, _, _ := strings.Cut(entry, "=")
	name, ok := strings.CutPrefix(rawName, "--")
	if !ok {
		name, ok = strings.CutPrefix(rawName, "-")
	}
	if !ok || name == "" || strings.HasPrefix(name, "-") {
		return "GOFLAGS"
	}
	if _, allowed := allowedMigrationGoFlags[name]; allowed {
		return ""
	}
	return "-" + name
}

// finish keeps recovery copies when a restore fails or a go command was reached before the failure.
// A child of that command can outlive it unseen, for example with redirected output.
func (r *migrationRecovery) finish(stepErr error, warnings io.Writer) error {
	if stepErr != nil {
		if r.goStarted {
			stepErr = fmt.Errorf("scaffold: a go process may still be running. Wait for it to exit, then compare go.mod and go.sum "+
				"against recovery directory %s before continuing: %w", r.dir, stepErr)
		}
		if restoreErr := restoreSnapshots(r.snapshots); restoreErr != nil {
			return errors.Join(stepErr, fmt.Errorf("scaffold: rollback incomplete, recovery directory %s: %w", r.dir, restoreErr))
		}
		if r.goStarted {
			return stepErr
		}
	}
	if err := os.RemoveAll(r.dir); err != nil {
		cleanupErr := fmt.Errorf("scaffold: remove recovery directory %s: %w", r.dir, err)
		if stepErr != nil {
			return errors.Join(stepErr, cleanupErr)
		}
		if _, warnErr := fmt.Fprintln(warnings, cleanupErr); warnErr != nil {
			fmt.Printf("%v (writing warning: %v)\n", cleanupErr, warnErr)
		}
	}
	return stepErr
}

// isMovedFrameworkPath reports whether frameworkPath equals destinationFrameworkPath or lies below it.
func isMovedFrameworkPath(frameworkPath string) bool {
	return isWithinModulePath(frameworkPath, destinationFrameworkPath)
}

// resolveMovedPath maps modulePath from legacyFrameworkPath to destinationFrameworkPath when equal to or below it.
func resolveMovedPath(modulePath string) (string, bool) {
	if !isWithinModulePath(modulePath, legacyFrameworkPath) {
		return modulePath, false
	}
	return destinationFrameworkPath + strings.TrimPrefix(modulePath, legacyFrameworkPath), true
}

// isWithinModulePath reports whether path equals modulePath or lies at a "/" boundary below it.
func isWithinModulePath(path, modulePath string) bool {
	return modulePath != "" && (path == modulePath || strings.HasPrefix(path, modulePath+"/"))
}

// readMovedRequirements parses goModPath once and returns its main module path plus moved requirements.
func readMovedRequirements(goModPath string) (string, []movedRequirement, error) {
	if _, err := statRegularFile(goModPath); err != nil {
		return "", nil, err
	}
	gm, err := astx.ParseGoMod(goModPath)
	if err != nil {
		return "", nil, fmt.Errorf("scaffold: parse %s: %w", goModPath, err)
	}
	moved := make([]movedRequirement, 0, len(gm.Require))
	for _, req := range gm.Require {
		if req.Path == gm.Module {
			continue
		}
		if newPath, ok := resolveMovedPath(req.Path); ok {
			moved = append(moved, movedRequirement{
				oldPath:  req.Path,
				newPath:  newPath,
				indirect: req.Indirect,
			})
		}
	}
	return gm.Module, moved, nil
}

// buildImportRewriteMap maps each moved requirement to its destination path and pins mainModule to itself.
func buildImportRewriteMap(mainModule string, moved []movedRequirement) map[string]string {
	mapping := make(map[string]string, len(moved)+1)
	for _, req := range moved {
		mapping[req.oldPath] = req.newPath
	}
	if mainModule != "" {
		mapping[mainModule] = mainModule
	}
	return mapping
}

// inspectGoMod reads the replace and tool directives of go.mod from `go mod edit -json` stdout only.
func inspectGoMod(ctx context.Context, runner *scaffold.Runner) (*goModEditJSON, error) {
	stdout, stderr, err := runner.RunStdout(ctx, scaffold.Command{
		Name:        "go",
		Args:        []string{"mod", "edit", "-json"},
		OutputLimit: maxGoModJSONBytes,
	})
	if err != nil {
		return nil, fmt.Errorf("scaffold: inspect go.mod: %w", commandError("go mod edit -json", err, stderr))
	}
	return decodeGoModEditJSON(stdout)
}

// checkMovedReplaces fails before any edit when go.mod contains a replace directive on a moved module path.
func checkMovedReplaces(directives *goModEditJSON) error {
	for _, rep := range directives.Replace {
		if _, ok := resolveMovedPath(rep.Old.Path); ok {
			return fmt.Errorf("scaffold: %s: %w", formatReplaceDirective(rep), errManualReplace)
		}
	}
	return nil
}

// decodeGoModEditJSON decodes exactly one JSON object containing a Module object key from `go mod edit -json` stdout.
func decodeGoModEditJSON(raw string) (*goModEditJSON, error) {
	rawBytes := []byte(raw)
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(rawBytes, &fields); err != nil {
		return nil, fmt.Errorf("scaffold: decode go mod edit json: %w", err)
	}
	rawModule, hasModule := fields["Module"]
	trimmedModule := bytes.TrimSpace(rawModule)
	if !hasModule || len(trimmedModule) == 0 || trimmedModule[0] != '{' {
		return nil, fmt.Errorf("scaffold: decode go mod edit json: %w", errInvalidGoModJSON)
	}
	var parsed goModEditJSON
	if unmarshalErr := json.Unmarshal(rawBytes, &parsed); unmarshalErr != nil {
		return nil, fmt.Errorf("scaffold: decode go mod edit json: %w", unmarshalErr)
	}
	return &parsed, nil
}

// formatReplaceDirective formats a parsed replace entry in go.mod directive syntax.
func formatReplaceDirective(rep goModReplace) string {
	return "replace " + formatModVersion(rep.Old) + " => " + formatModVersion(rep.New)
}

// formatModVersion formats a module path and optional version string.
func formatModVersion(mod goModVersion) string {
	if mod.Version == "" {
		return mod.Path
	}
	return mod.Path + " " + mod.Version
}

// collectModuleGoFiles walks root to collect regular Go files in the main module and refuses unsafe entries.
func collectModuleGoFiles(ctx context.Context, root string) ([]string, error) {
	return collectModuleGoFilesWithin(ctx, root, astx.DefaultMaxFiles)
}

// collectModuleGoFilesWithin collects at most limit files of the main module; files of nested modules do not count.
func collectModuleGoFilesWithin(ctx context.Context, root string, limit int) ([]string, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("scaffold: resolve module root: %w", err)
	}
	canonicalRoot, evalErr := filepath.EvalSymlinks(absRoot)
	if evalErr != nil {
		return nil, fmt.Errorf("scaffold: evaluate module root: %w", evalErr)
	}
	collector := &moduleFileCollector{
		root:          root,
		canonicalRoot: canonicalRoot,
		dirHasGoMod:   make(map[string]bool),
		limit:         limit,
	}
	opts := astx.WalkOptions{IncludeTests: true, MaxFiles: maxWalkedGoFiles}
	if walkErr := astx.Walk(ctx, root, opts, collector.visit); walkErr != nil {
		return nil, fmt.Errorf("scaffold: walk module sources: %w", walkErr)
	}
	return collector.files, nil
}

// visit records path when it belongs to the root module and resolves to a regular file outside nested modules or vendor.
func (c *moduleFileCollector) visit(path string) error {
	relPath, relErr := filepath.Rel(c.root, path)
	if relErr != nil {
		return fmt.Errorf("scaffold: relative path %s: %w", path, relErr)
	}
	nested, err := belongsToNestedModule(c.canonicalRoot, relPath, c.dirHasGoMod)
	if err != nil {
		return err
	}
	if nested {
		return nil
	}
	include, entryErr := c.checkSourceEntry(path)
	if entryErr != nil {
		return entryErr
	}
	if !include {
		return nil
	}
	if len(c.files) >= c.limit {
		return fmt.Errorf("scaffold: %w: more than %d in this module", astx.ErrTooManyFiles, c.limit)
	}
	c.files = append(c.files, path)
	return nil
}

// checkSourceEntry accepts regular files, validates symlinks, and refuses FIFOs, sockets, devices, or other modes.
func (c *moduleFileCollector) checkSourceEntry(path string) (bool, error) {
	info, statErr := os.Lstat(path)
	if statErr != nil {
		return false, fmt.Errorf("scaffold: stat %s: %w", path, statErr)
	}
	if info.Mode().IsRegular() {
		return true, nil
	}
	if info.Mode()&fs.ModeSymlink == 0 {
		return false, fmt.Errorf("scaffold: %s: %w", path, errNonRegularSource)
	}
	return c.checkSymlinkEntry(path)
}

// checkSymlinkEntry validates a symlinked Go source against module root, vendor, nested modules, and target file mode.
func (c *moduleFileCollector) checkSymlinkEntry(path string) (bool, error) {
	target, targetErr := resolveSymlinkTarget(path)
	if targetErr != nil {
		return false, targetErr
	}
	relTarget, relErr := filepath.Rel(c.canonicalRoot, target)
	if relErr != nil || !filepath.IsLocal(relTarget) {
		return false, fmt.Errorf("scaffold: %s: %w: %s", path, errSymlinkOutsideModule, target)
	}
	if isInsideVendor(relTarget) {
		return false, nil
	}
	nested, nestedErr := belongsToNestedModule(c.canonicalRoot, relTarget, c.dirHasGoMod)
	if nestedErr != nil {
		return false, nestedErr
	}
	if nested {
		return false, nil
	}
	if modeErr := checkRegularTargetIfExists(path, target); modeErr != nil {
		return false, modeErr
	}
	return true, nil
}

// isInsideVendor reports whether relPath resides beneath a vendor directory within the module.
func isInsideVendor(relPath string) bool {
	dir := filepath.Clean(filepath.Dir(relPath))
	if dir == "." {
		return false
	}
	return slices.Contains(strings.Split(filepath.ToSlash(dir), "/"), "vendor")
}

// checkRegularTargetIfExists refuses linkPath when its resolved target exists and is not a regular file.
func checkRegularTargetIfExists(linkPath, target string) error {
	targetInfo, statErr := os.Stat(target)
	if statErr != nil {
		if errors.Is(statErr, fs.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("scaffold: stat %s: %w", linkPath, statErr)
	}
	if !targetInfo.Mode().IsRegular() {
		return fmt.Errorf("scaffold: %s: %w", linkPath, errNonRegularSource)
	}
	return nil
}

// resolveSymlinkTarget evaluates path's canonical absolute destination, even when the leaf does not exist.
func resolveSymlinkTarget(path string) (string, error) {
	current, absErr := filepath.Abs(path)
	if absErr != nil {
		return "", fmt.Errorf("scaffold: abs %s: %w", path, absErr)
	}
	for range maxSymlinkHops {
		resolved, evalErr := filepath.EvalSymlinks(current)
		if evalErr == nil {
			return resolved, nil
		}
		if !errors.Is(evalErr, fs.ErrNotExist) {
			return "", fmt.Errorf("scaffold: eval %s: %w", path, evalErr)
		}
		next, isLink, stepErr := readDanglingSymlinkStep(path, current, evalErr)
		if stepErr != nil {
			return "", stepErr
		}
		if !isLink {
			return next, nil
		}
		current = next
	}
	return "", fmt.Errorf("scaffold: eval %s: %w", path, errTooManySymlinkHops)
}

// readDanglingSymlinkStep advances one symlink hop from current or resolves current's canonical parent at a missing leaf.
func readDanglingSymlinkStep(origin, current string, evalErr error) (string, bool, error) {
	info, lstatErr := os.Lstat(current)
	if lstatErr != nil {
		if !errors.Is(lstatErr, fs.ErrNotExist) {
			return "", false, fmt.Errorf("scaffold: stat %s: %w", origin, lstatErr)
		}
		parentDir, parentErr := filepath.EvalSymlinks(filepath.Dir(current))
		if parentErr != nil {
			return "", false, fmt.Errorf("scaffold: eval %s: %w", origin, evalErr)
		}
		return filepath.Join(parentDir, filepath.Base(current)), false, nil
	}
	if info.Mode()&fs.ModeSymlink == 0 {
		return current, false, nil
	}
	rawTarget, linkErr := os.Readlink(current)
	if linkErr != nil {
		return "", false, fmt.Errorf("scaffold: readlink %s: %w", origin, linkErr)
	}
	if !filepath.IsAbs(rawTarget) {
		rawTarget = filepath.Join(filepath.Dir(current), rawTarget)
	}
	return filepath.Clean(rawTarget), true, nil
}

// applyMovedMigration rewrites imports, drops old requires, fetches moved modules, and runs `go mod tidy`.
func applyMovedMigration(
	ctx context.Context,
	runner *scaffold.Runner,
	plan movedMigrationPlan,
	recovery *migrationRecovery,
) (int, error) {
	moduleFiles, captureErr := captureModuleFiles(recovery.dir)
	if captureErr != nil {
		return 0, captureErr
	}
	rewritten, err := rewriteModuleImports(ctx, plan.files, plan.rewriteMap, recovery)
	if err != nil {
		return 0, err
	}
	// A source rewrite failure leaves the module files untouched.
	recovery.snapshots = append(recovery.snapshots, moduleFiles...)
	recovery.goStarted = true
	if dropErr := editMovedDirectives(ctx, runner, plan); dropErr != nil {
		return 0, dropErr
	}
	if getErr := fetchMovedTargets(ctx, runner, plan); getErr != nil {
		return 0, getErr
	}
	if tidyErr := tidyMovedModule(ctx, runner); tidyErr != nil {
		return 0, tidyErr
	}
	return rewritten, nil
}

// fetchMovedTargets runs `go get` for the destination framework version and direct moved dependencies.
func fetchMovedTargets(ctx context.Context, runner *scaffold.Runner, plan movedMigrationPlan) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("scaffold: get moved modules: %w", ctxErr)
	}
	targets := buildMovedGetTargets(plan.frameworkPath, plan.version, plan.moved)
	targetSummary := strings.Join(targets, " ")
	fmt.Printf("Running: go get %s\n", targetSummary)
	getArgs := append([]string{"get"}, targets...)
	out, getErr := runGoCommand(ctx, runner, getArgs...)
	if getErr != nil {
		return fmt.Errorf("scaffold: get moved modules: %w", commandError("go get "+targetSummary, getErr, out))
	}
	return nil
}

// tidyMovedModule runs `go mod tidy` unless ctx has already been canceled.
func tidyMovedModule(ctx context.Context, runner *scaffold.Runner) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("scaffold: tidy moved modules: %w", ctxErr)
	}
	fmt.Printf("Running: go mod tidy\n")
	out, tidyErr := runGoCommand(ctx, runner, "mod", "tidy")
	if tidyErr != nil {
		return fmt.Errorf("scaffold: tidy moved modules: %w", commandError("go mod tidy", tidyErr, out))
	}
	return nil
}

// rewriteModuleImports rewrites moved imports across files and snapshots each changed canonical file for rollback.
func rewriteModuleImports(
	ctx context.Context,
	files []string,
	rewriteMap map[string]string,
	recovery *migrationRecovery,
) (int, error) {
	rewritten := 0
	for _, path := range files {
		if err := ctx.Err(); err != nil {
			return 0, fmt.Errorf("scaffold: walk module sources: %w", err)
		}
		changed, rewriteErr := rewriteOneModuleFile(path, rewriteMap, recovery)
		if rewriteErr != nil {
			return 0, rewriteErr
		}
		if changed {
			rewritten++
		}
	}
	return rewritten, nil
}

// rewriteOneModuleFile snapshots path's canonical target and atomically rewrites its moved imports via a copy.
func rewriteOneModuleFile(
	path string,
	rewriteMap map[string]string,
	recovery *migrationRecovery,
) (bool, error) {
	return rewriteOneModuleFileWithRename(path, rewriteMap, recovery, os.Rename)
}

// rewriteOneModuleFileWithRename rewrites a same-directory temporary copy and renames it over path's canonical target.
func rewriteOneModuleFileWithRename(
	path string,
	rewriteMap map[string]string,
	recovery *migrationRecovery,
	renameFn func(oldpath, newpath string) error,
) (bool, error) {
	canonicalPath, resolveErr := filepath.EvalSymlinks(path)
	if resolveErr != nil {
		return false, fmt.Errorf("scaffold: resolve %s: %w", path, resolveErr)
	}
	snap, snapErr := captureFile(canonicalPath, astx.MaxSourceSize, false)
	if snapErr != nil {
		return false, snapErr
	}
	tmpPath, copyErr := writeTempFile(filepath.Dir(canonicalPath), tempRewritePattern, snap.data, snap.perm)
	if copyErr != nil {
		return false, fmt.Errorf("scaffold: rewrite %s: %w", path, copyErr)
	}
	changed, rewriteErr := recovery.rewriteTempOver(path, tmpPath, &snap, rewriteMap, renameFn)
	if rewriteErr != nil || !changed {
		return false, discardTemp(tmpPath, rewriteErr)
	}
	recovery.snapshots = append(recovery.snapshots, snap)
	return true, nil
}

// rewriteTempOver saves the original before rename so a full disk cannot strand it in memory.
func (r *migrationRecovery) rewriteTempOver(
	path, tmpPath string,
	snap *fileSnapshot,
	rewriteMap map[string]string,
	renameFn func(oldpath, newpath string) error,
) (bool, error) {
	changed, rewriteErr := astx.RewriteImportsFile(tmpPath, rewriteMap)
	if rewriteErr != nil {
		return false, fmt.Errorf("scaffold: rewrite %s: %w", path, rewriteErr)
	}
	if !changed {
		return false, nil
	}
	if chmodErr := os.Chmod(tmpPath, snap.perm); chmodErr != nil {
		return false, fmt.Errorf("scaffold: chmod %s: %w", path, chmodErr)
	}
	if err := snap.saveRecovery(r.dir); err != nil {
		return false, err
	}
	if renameErr := renameFn(tmpPath, snap.path); renameErr != nil {
		return false, fmt.Errorf("scaffold: rewrite %s: %w", path, renameErr)
	}
	return true, nil
}

// belongsToNestedModule reports whether relPath resides under a subdirectory that defines its own go.mod.
func belongsToNestedModule(root, relPath string, dirHasGoMod map[string]bool) (bool, error) {
	dir := filepath.Clean(filepath.Dir(relPath))
	if dir == "." {
		return false, nil
	}
	parts := strings.Split(filepath.ToSlash(dir), "/")
	for i := range parts {
		ancestor := filepath.Join(parts[:i+1]...)
		hasMod, err := directoryHasGoMod(root, ancestor, dirHasGoMod)
		if err != nil {
			return false, err
		}
		if hasMod {
			return true, nil
		}
	}
	return false, nil
}

// directoryHasGoMod reports and caches whether relDir under root contains a non-directory go.mod entry.
func directoryHasGoMod(root, relDir string, cache map[string]bool) (bool, error) {
	if cached, ok := cache[relDir]; ok {
		return cached, nil
	}
	modPath := filepath.Join(root, relDir, "go.mod")
	info, err := os.Stat(modPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			cache[relDir] = false
			return false, nil
		}
		return false, fmt.Errorf("scaffold: stat %s: %w", modPath, err)
	}
	hasMod := !info.IsDir()
	cache[relDir] = hasMod
	return hasMod, nil
}

// editMovedDirectives drops every moved requirement and updates external moved tool directives.
func editMovedDirectives(
	ctx context.Context,
	runner *scaffold.Runner,
	plan movedMigrationPlan,
) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("scaffold: edit moved directives: %w", ctxErr)
	}
	args := make([]string, 0, 2+len(plan.moved)+2*len(plan.tools))
	args = append(args, "mod", "edit")
	seen := make(map[string]bool, len(plan.moved))
	for _, req := range plan.moved {
		if seen[req.oldPath] {
			continue
		}
		seen[req.oldPath] = true
		args = append(args, "-droprequire="+req.oldPath)
	}
	for _, tool := range plan.tools {
		if isAppLocalTool(tool.Path, plan) {
			continue
		}
		if next, ok := resolveMovedPath(tool.Path); ok {
			args = append(args, "-droptool="+tool.Path, "-tool="+next)
		}
	}
	out, err := runGoCommand(ctx, runner, args...)
	if err != nil {
		return fmt.Errorf("scaffold: edit moved directives: %w", commandError("go mod edit", err, out))
	}
	return nil
}

// isAppLocalTool reports whether the main module, not a moved module required below its path, owns toolPath.
func isAppLocalTool(toolPath string, plan movedMigrationPlan) bool {
	if !isWithinModulePath(toolPath, plan.mainModule) {
		return false
	}
	resolved, _ := astx.Resolve(toolPath, plan.rewriteMap)
	return resolved == toolPath
}

// buildMovedGetTargets builds the target slice for frameworkPath@version plus direct moved modules@latest.
func buildMovedGetTargets(frameworkPath, version string, moved []movedRequirement) []string {
	targets := make([]string, 0, 1+len(moved))
	targets = append(targets, frameworkPath+"@"+version)
	seen := map[string]bool{frameworkPath: true}
	for _, req := range moved {
		if req.indirect || seen[req.newPath] {
			continue
		}
		seen[req.newPath] = true
		targets = append(targets, req.newPath+"@latest")
	}
	return targets
}

// captureModuleFiles protects both files before the first Go command that can change them.
func captureModuleFiles(dir string) ([]fileSnapshot, error) {
	modSnap, err := captureFile("go.mod", astx.MaxGoModSize, false)
	if err != nil {
		return nil, err
	}
	sumSnap, sumErr := captureFile("go.sum", maxGoSumSize, true)
	if sumErr != nil {
		return nil, sumErr
	}
	if modErr := modSnap.saveRecovery(dir); modErr != nil {
		return nil, modErr
	}
	if saveErr := sumSnap.saveRecovery(dir); saveErr != nil {
		return nil, saveErr
	}
	return []fileSnapshot{modSnap, sumSnap}, nil
}

// saveRecovery uses unique names so sources with the same base name cannot overwrite each other.
func (snap *fileSnapshot) saveRecovery(dir string) error {
	if !snap.existed {
		return nil
	}
	path, err := writeTempFile(dir, "original-*.bak", snap.data, 0o600)
	if err != nil {
		return fmt.Errorf("scaffold: save recovery for %s: %w", snap.path, err)
	}
	snap.recoveryPath = path
	return nil
}

// statRegularFile follows symlinks and rejects pipes before a read can block.
func statRegularFile(path string) (fs.FileInfo, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("scaffold: stat %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("scaffold: %s: %w", path, errNonRegularSource)
	}
	return info, nil
}

// captureFile snapshots path's bytes and permission mode up to limit bytes.
func captureFile(path string, limit int64, allowMissing bool) (fileSnapshot, error) {
	info, err := statRegularFile(path)
	if err != nil {
		if !allowMissing || !errors.Is(err, fs.ErrNotExist) {
			return fileSnapshot{}, err
		}
		return captureMissingFile(path)
	}
	data, readErr := astx.ReadFileBounded(path, limit)
	if readErr != nil {
		return fileSnapshot{}, fmt.Errorf("scaffold: read %s: %w", path, readErr)
	}
	return fileSnapshot{
		path:    path,
		data:    data,
		perm:    info.Mode().Perm(),
		existed: true,
	}, nil
}

// captureMissingFile records path as absent, but refuses a dangling symlink: rollback would remove the link and leave
// the target a go command created through it.
func captureMissingFile(path string) (fileSnapshot, error) {
	_, err := os.Lstat(path)
	if err == nil {
		return fileSnapshot{}, fmt.Errorf("scaffold: %s: %w", path, errDanglingSymlink)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return fileSnapshot{}, fmt.Errorf("scaffold: stat %s: %w", path, err)
	}
	return fileSnapshot{path: path, existed: false}, nil
}

// restoreSnapshots puts every recorded file back byte-for-byte in reverse order and joins any restore errors.
func restoreSnapshots(snapshots []fileSnapshot) error {
	var restoreErr error
	for _, snapshot := range slices.Backward(snapshots) {
		if err := restoreOneSnapshot(snapshot); err != nil {
			restoreErr = errors.Join(restoreErr, err)
		}
	}
	return restoreErr
}

// restoreOneSnapshot writes back an existing snapshot via copy-and-rename or removes an absent file.
func restoreOneSnapshot(snap fileSnapshot) error {
	if !snap.existed {
		if err := os.Remove(snap.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("scaffold: remove %s: %w", snap.path, err)
		}
		return nil
	}
	targetPath, err := resolveRestoreTarget(snap.path)
	if err == nil {
		err = writeAtomicFile(targetPath, snap.data, snap.perm)
	}
	if err != nil {
		return fmt.Errorf("scaffold: restore %s (recovery file: %s): %w", snap.path, snap.recoveryPath, err)
	}
	return nil
}

// resolveRestoreTarget resolves symlinks on path so atomic restore updates the target file without replacing a symlink.
func resolveRestoreTarget(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return path, nil
		}
		return "", fmt.Errorf("scaffold: stat %s: %w", path, err)
	}
	if info.Mode()&fs.ModeSymlink == 0 {
		return path, nil
	}
	return resolveSymlinkTarget(path)
}

// writeAtomicFile writes data to a same-directory temporary copy with perm and renames it over targetPath.
func writeAtomicFile(targetPath string, data []byte, perm fs.FileMode) error {
	tmpPath, err := writeTempFile(filepath.Dir(targetPath), tempRewritePattern, data, perm)
	if err != nil {
		return err
	}
	if renameErr := os.Rename(tmpPath, targetPath); renameErr != nil {
		return discardTemp(tmpPath, fmt.Errorf("scaffold: rename temp over %s: %w", targetPath, renameErr))
	}
	return nil
}

// discardTemp removes an unused temporary file and returns cause, joined with the reason when the file stays behind.
func discardTemp(path string, cause error) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return errors.Join(cause, fmt.Errorf("scaffold: remove temp %s: %w", path, err))
	}
	return cause
}

// writeTempFile creates a unique file matching pattern in dir, writes data, and sets exact perm bits.
func writeTempFile(dir, pattern string, data []byte, perm fs.FileMode) (string, error) {
	file, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return "", fmt.Errorf("scaffold: create temp in %s: %w", dir, err)
	}
	name := file.Name()
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr != nil {
		return "", discardTemp(name, fmt.Errorf("scaffold: write temp %s: %w", name, writeErr))
	}
	if closeErr != nil {
		return "", discardTemp(name, fmt.Errorf("scaffold: close temp %s: %w", name, closeErr))
	}
	if chmodErr := os.Chmod(name, perm); chmodErr != nil {
		return "", discardTemp(name, fmt.Errorf("scaffold: chmod temp %s: %w", name, chmodErr))
	}
	return name, nil
}
