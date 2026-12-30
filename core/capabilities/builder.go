// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package capabilities

import (
	"errors"
	"fmt"
	"go/token"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// ErrUnknownBuilder reports an unknown builder module name passed to [Index.Select].
var ErrUnknownBuilder = errors.New("capabilities: unknown builder")

var (
	builderNameRE = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	configPathRE  = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z0-9][a-z0-9_]*)+$`)
)

// Builder describes how the application builder wires a package.
type Builder struct {
	// Name is the short module name a user selects; multiple packages may share it.
	Name string `yaml:"name" json:"name"`
	// Option is the exported fx option variable in this package.
	Option string `yaml:"option" json:"option"`
	// Requires lists capability keys added to the selection when this package is chosen.
	Requires []string `yaml:"requires,omitempty" json:"requires,omitempty"`
	// Supply lists exported types in this package that the application must provide itself.
	Supply []string `yaml:"supply,omitempty" json:"supply,omitempty"`
	// Config declares starter keys and CompoundKeys entries for this package.
	Config BuilderConfig `yaml:"config,omitempty" json:"config,omitzero"`
	// Migrations names the package's embedded migration FS or migration function.
	Migrations *BuilderMigrations `yaml:"migrations,omitempty" json:"migrations,omitempty"`
	// Readiness is an optional exported fx option registering dependency readiness checks.
	Readiness string `yaml:"readiness,omitempty" json:"readiness,omitempty"`
}

// BuilderConfig lists configuration keys for a builder-selectable package.
type BuilderConfig struct {
	// Keys are starter configuration paths a user must or usually does set.
	Keys []string `yaml:"keys,omitempty" json:"keys,omitempty"`
	// Compound lists underscore-bearing paths for config.Options.CompoundKeys.
	Compound []string `yaml:"compound,omitempty" json:"compound,omitempty"`
}

// BuilderMigrations names either an embedded migration FS or a migration function.
type BuilderMigrations struct {
	// FS is an exported embed.FS or fs.FS variable holding SQL migrations.
	FS string `yaml:"fs,omitempty" json:"fs,omitempty"`
	// Func is an exported migration function in the package.
	Func string `yaml:"func,omitempty" json:"func,omitempty"`
}

// isExportedIdent reports whether name is a valid exported Go identifier.
func isExportedIdent(name string) bool {
	return token.IsIdentifier(name) && token.IsExported(name)
}

// validateUniqueItems checks that items contains no duplicates and every entry satisfies ok.
func validateUniqueItems(importPath, field string, items []string, ok func(string) bool, rule string) error {
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		if !ok(item) {
			return fmt.Errorf("%w: %s: builder %s %q %s", ErrInvalid, importPath, field, item, rule)
		}
		if seen[item] {
			return fmt.Errorf("%w: %s: duplicate builder %s %q", ErrInvalid, importPath, field, item)
		}
		seen[item] = true
	}
	return nil
}

// validateBuilder checks per-package builder syntax and identifier rules.
func validateBuilder(p *Package) error {
	b := p.Builder
	if b == nil {
		return nil
	}
	if !builderNameRE.MatchString(b.Name) {
		return fmt.Errorf("%w: %s: invalid builder name %q", ErrInvalid, p.Import, b.Name)
	}
	if !isExportedIdent(b.Option) {
		return fmt.Errorf("%w: %s: builder option %q must be an exported Go identifier", ErrInvalid, p.Import, b.Option)
	}
	if b.Readiness != "" && !isExportedIdent(b.Readiness) {
		return fmt.Errorf("%w: %s: builder readiness %q must be an exported Go identifier", ErrInvalid, p.Import, b.Readiness)
	}
	if err := validateBuilderLists(p); err != nil {
		return err
	}
	return validateMigrations(p.Import, b.Migrations)
}

// validateBuilderLists checks requires, supply, and config lists for syntax and duplicates.
func validateBuilderLists(p *Package) error {
	b := p.Builder
	if err := validateUniqueItems(p.Import, "requires", b.Requires, keyRE.MatchString, "is not a valid capability key"); err != nil {
		return err
	}
	for _, req := range b.Requires {
		if slices.Contains(p.Capabilities, req) {
			return fmt.Errorf("%w: %s: builder cannot require own capability %q", ErrInvalid, p.Import, req)
		}
	}
	if err := validateUniqueItems(p.Import, "supply", b.Supply, isExportedIdent, "must be an exported Go identifier"); err != nil {
		return err
	}
	if err := validateUniqueItems(p.Import, "config key", b.Config.Keys, configPathRE.MatchString, "must be a dotted lowercase path"); err != nil {
		return err
	}
	return validateUniqueItems(p.Import, "compound key", b.Config.Compound, configPathRE.MatchString, "must be a dotted lowercase path")
}

// validateMigrations enforces that a migrations block declares exactly one exported symbol.
func validateMigrations(importPath string, m *BuilderMigrations) error {
	if m == nil {
		return nil
	}
	if (m.FS == "") == (m.Func == "") {
		return fmt.Errorf("%w: %s: builder migrations must set exactly one of fs or func", ErrInvalid, importPath)
	}
	sym := m.FS
	if sym == "" {
		sym = m.Func
	}
	if !isExportedIdent(sym) {
		return fmt.Errorf("%w: %s: builder migrations symbol %q must be an exported Go identifier", ErrInvalid, importPath, sym)
	}
	return nil
}

// validateBuilders checks cross-package builder requirements and rejects dependency cycles.
func (idx *Index) validateBuilders() error {
	deps, wanted, err := idx.builderDeps()
	if err != nil {
		return err
	}
	_, err = idx.orderBuilderPackages(wanted, deps)
	return err
}

// builderCapabilityProviders maps each capability key to the file-ordered indices of builder packages providing it.
func (idx *Index) builderCapabilityProviders() map[string][]int {
	providers := make(map[string][]int)
	for i := range idx.Packages {
		if idx.Packages[i].Builder == nil {
			continue
		}
		for _, k := range idx.Packages[i].Capabilities {
			providers[k] = append(providers[k], i)
		}
	}
	return providers
}

// builderDeps resolves each builder package's required capability keys to sorted provider package indices.
func (idx *Index) builderDeps() ([][]int, []bool, error) {
	providers := idx.builderCapabilityProviders()
	deps := make([][]int, len(idx.Packages))
	wanted := make([]bool, len(idx.Packages))
	for i := range idx.Packages {
		p := &idx.Packages[i]
		if p.Builder == nil {
			continue
		}
		wanted[i] = true
		pkgDeps, err := resolvePackageDeps(p, providers)
		if err != nil {
			return nil, nil, err
		}
		deps[i] = pkgDeps
	}
	return deps, wanted, nil
}

// resolvePackageDeps resolves one package's builder requirements to unique, file-ordered package indices.
func resolvePackageDeps(p *Package, providers map[string][]int) ([]int, error) {
	if len(p.Builder.Requires) == 0 {
		return nil, nil
	}
	seen := make(map[int]bool, len(p.Builder.Requires))
	out := make([]int, 0, len(p.Builder.Requires))
	for _, req := range p.Builder.Requires {
		prov := providers[req]
		if len(prov) == 0 {
			return nil, fmt.Errorf("%w: %s: builder requires %q without a builder provider", ErrInvalid, p.Import, req)
		}
		for _, idx := range prov {
			if !seen[idx] {
				seen[idx] = true
				out = append(out, idx)
			}
		}
	}
	slices.Sort(out)
	return out, nil
}

type orderFrame struct {
	pkg  int
	edge int
}

type visitState uint8

const (
	unvisited visitState = iota
	visiting
	done
)

// builderOrder is one depth-first walk over the builder requirements of idx.
type builderOrder struct {
	idx   *Index
	deps  [][]int
	state []visitState
	stack []orderFrame
	out   []Package
}

// orderBuilderPackages emits wanted packages once with requirements first and file order otherwise.
func (idx *Index) orderBuilderPackages(wanted []bool, deps [][]int) ([]Package, error) {
	n := len(idx.Packages)
	o := builderOrder{
		idx:   idx,
		deps:  deps,
		state: make([]visitState, n),
		stack: make([]orderFrame, 0, n),
		out:   make([]Package, 0, n),
	}
	for start := range n {
		if !wanted[start] || o.state[start] == done {
			continue
		}
		if err := o.visit(start); err != nil {
			return nil, err
		}
	}
	return o.out, nil
}

// visit emits start after everything it requires; the step bound covers every package and edge once.
func (o *builderOrder) visit(start int) error {
	o.push(start)
	n := len(o.idx.Packages)
	maxSteps := n*(n+2) + 1
	for steps := 0; len(o.stack) > 0 && steps < maxSteps; steps++ {
		if err := o.step(); err != nil {
			return err
		}
	}
	if len(o.stack) > 0 {
		return fmt.Errorf("%w: %s: builder dependency depth exceeded", ErrInvalid, o.idx.Packages[start].Import)
	}
	return nil
}

func (o *builderOrder) push(pkg int) {
	o.state[pkg] = visiting
	o.stack = append(o.stack, orderFrame{pkg: pkg})
}

// step follows the next requirement of the top package, or emits the package when none is left.
func (o *builderOrder) step() error {
	top := &o.stack[len(o.stack)-1]
	if top.edge >= len(o.deps[top.pkg]) {
		o.state[top.pkg] = done
		o.out = append(o.out, o.idx.Packages[top.pkg])
		o.stack = o.stack[:len(o.stack)-1]
		return nil
	}
	dep := o.deps[top.pkg][top.edge]
	top.edge++
	switch o.state[dep] {
	case visiting:
		return fmt.Errorf("%w: %s: builder requires cycle", ErrInvalid, o.idx.Packages[dep].Import)
	case unvisited:
		o.push(dep)
	case done:
	}
	return nil
}

// BuilderNames returns every distinct builder module name, sorted.
func (idx *Index) BuilderNames() []string {
	seen := make(map[string]bool)
	for i := range idx.Packages {
		if b := idx.Packages[i].Builder; b != nil && b.Name != "" {
			seen[b.Name] = true
		}
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Select returns the packages for names plus everything they transitively require,
// each once, requirements first, otherwise in file order.
func (idx *Index) Select(names []string) ([]Package, error) {
	byName := make(map[string][]int)
	for i := range idx.Packages {
		if b := idx.Packages[i].Builder; b != nil && b.Name != "" {
			byName[b.Name] = append(byName[b.Name], i)
		}
	}
	for _, name := range names {
		if len(byName[name]) == 0 {
			known := idx.BuilderNames()
			if len(known) == 0 {
				return nil, fmt.Errorf("%w %q (known: none)", ErrUnknownBuilder, name)
			}
			return nil, fmt.Errorf("%w %q (known: %s)", ErrUnknownBuilder, name, strings.Join(known, ", "))
		}
	}
	if len(names) == 0 {
		return nil, nil
	}
	deps, _, err := idx.builderDeps()
	if err != nil {
		return nil, err
	}
	wanted := expandBuilderSelection(names, byName, deps, len(idx.Packages))
	return idx.orderBuilderPackages(wanted, deps)
}

// expandBuilderSelection marks every package matching names and their transitive requirements.
func expandBuilderSelection(names []string, byName map[string][]int, deps [][]int, total int) []bool {
	wanted := make([]bool, total)
	queue := make([]int, 0, total)
	for _, name := range names {
		for _, pkgIdx := range byName[name] {
			if !wanted[pkgIdx] {
				wanted[pkgIdx] = true
				queue = append(queue, pkgIdx)
			}
		}
	}
	for head := 0; head < len(queue) && head < total; head++ {
		for _, dep := range deps[queue[head]] {
			if !wanted[dep] {
				wanted[dep] = true
				queue = append(queue, dep)
			}
		}
	}
	return wanted
}
