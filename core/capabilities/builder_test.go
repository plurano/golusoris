// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package capabilities_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/golusoris/golusoris/core/capabilities"
)

const validBuilderYAML = `version: 1
framework: github.com/golusoris/golusoris
modules:
  - github.com/golusoris/golusoris/core
packages:
  - import: github.com/golusoris/golusoris/core/config
    module: github.com/golusoris/golusoris/core
    domain: config
    capabilities: [config.loader]
  - import: github.com/golusoris/golusoris/authz
    domain: authz
    capabilities: [authz.casbin]
    builder:
      name: authz
      option: Module
      supply: [Options]
  - import: github.com/golusoris/golusoris/db/migrate
    domain: db
    capabilities: [db.migrate]
    builder:
      name: db
      option: Module
      requires: [db.postgres]
      config:
        keys: [db.migrate.path, db.migrate.auto]
  - import: github.com/golusoris/golusoris/db/pgx
    domain: db
    capabilities: [db.postgres]
    builder:
      name: db
      option: Module
      config:
        keys: [db.dsn]
        compound: [db.connect_timeout]
      readiness: ReadinessModule
  - import: github.com/golusoris/golusoris/jobs
    domain: jobs
    capabilities: [jobs.queue]
    builder:
      name: jobs
      option: Module
      requires: [db.postgres]
      config:
        compound: [jobs.producer_only]
      migrations:
        func: Migrate
  - import: github.com/golusoris/golusoris/outbox
    domain: outbox
    capabilities: [jobs.outbox]
    builder:
      name: outbox
      option: Module
      requires: [db.migrate, jobs.queue]
      supply: [Dispatcher]
      config:
        keys: [outbox.enabled]
        compound: [outbox.retry_delay]
      migrations:
        fs: MigrationsFS
`

const builderRejectionBase = `version: 1
framework: github.com/golusoris/golusoris
packages:
  - import: github.com/golusoris/golusoris/core/nonbuilder
    domain: core
    capabilities: [core.plain]
  - import: github.com/golusoris/golusoris/db/pgx
    domain: db
    capabilities: [db.postgres]
    builder:
      name: db
      option: Module
`

const targetBuilderImport = "github.com/golusoris/golusoris/pkg/target"

// withTargetBuilder appends a target package carrying builderBlock to builderRejectionBase.
func withTargetBuilder(builderBlock string) string {
	return builderRejectionBase + "  - import: " + targetBuilderImport + "\n    domain: app\n    capabilities: [app.svc]\n    builder:\n" + builderBlock
}

// packageImports extracts the short repository-relative import path of each package in pkgs.
func packageImports(pkgs []capabilities.Package) []string {
	out := make([]string, 0, len(pkgs))
	for _, p := range pkgs {
		out = append(out, strings.TrimPrefix(p.Import, "github.com/golusoris/golusoris/"))
	}
	return out
}

// assertInvalidWithImport checks that src fails Parse with ErrInvalid naming wantImport.
func assertInvalidWithImport(t *testing.T, src, wantImport string) {
	t.Helper()
	_, err := capabilities.Parse([]byte(src))
	if !errors.Is(err, capabilities.ErrInvalid) {
		t.Fatalf("got err = %v, want ErrInvalid", err)
	}
	if !strings.Contains(err.Error(), wantImport) {
		t.Fatalf("error %q does not name import %q", err.Error(), wantImport)
	}
}

// TestBuilderParseAndFields verifies decoding of every builder schema field.
func TestBuilderParseAndFields(t *testing.T) {
	t.Parallel()
	idx, err := capabilities.Parse([]byte(validBuilderYAML))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	wantNames := []string{"authz", "db", "jobs", "outbox"}
	if got := idx.BuilderNames(); !slices.Equal(got, wantNames) {
		t.Fatalf("BuilderNames() = %v, want %v", got, wantNames)
	}
	for _, tc := range []struct {
		pkg  string
		want capabilities.Builder
	}{
		{"db/pgx", capabilities.Builder{
			Name: "db", Option: "Module", Readiness: "ReadinessModule",
			Config: capabilities.BuilderConfig{Keys: []string{"db.dsn"}, Compound: []string{"db.connect_timeout"}},
		}},
		{"outbox", capabilities.Builder{
			Name: "outbox", Option: "Module",
			Requires:   []string{"db.migrate", "jobs.queue"},
			Supply:     []string{"Dispatcher"},
			Config:     capabilities.BuilderConfig{Keys: []string{"outbox.enabled"}, Compound: []string{"outbox.retry_delay"}},
			Migrations: &capabilities.BuilderMigrations{FS: "MigrationsFS"},
		}},
		{"jobs", capabilities.Builder{
			Name: "jobs", Option: "Module",
			Requires:   []string{"db.postgres"},
			Config:     capabilities.BuilderConfig{Compound: []string{"jobs.producer_only"}},
			Migrations: &capabilities.BuilderMigrations{Func: "Migrate"},
		}},
	} {
		pkg, ok := idx.Lookup("github.com/golusoris/golusoris/" + tc.pkg)
		if !ok || pkg.Builder == nil {
			t.Fatalf("%s: no builder block", tc.pkg)
		}
		if !reflect.DeepEqual(*pkg.Builder, tc.want) {
			t.Fatalf("%s builder = %+v, want %+v", tc.pkg, *pkg.Builder, tc.want)
		}
	}
}

// TestBuilderBoundaryCases verifies single-character and hyphenated names, empty selections, and indices without builders.
func TestBuilderBoundaryCases(t *testing.T) {
	t.Parallel()
	plainIdx, err := capabilities.Parse([]byte(valid))
	if err != nil {
		t.Fatalf("Parse plain: %v", err)
	}
	if names := plainIdx.BuilderNames(); len(names) != 0 {
		t.Fatalf("plain BuilderNames() = %v, want empty", names)
	}
	if pkgs, selErr := plainIdx.Select(nil); selErr != nil || len(pkgs) != 0 {
		t.Fatalf("plain Select(nil) = %v, %v; want empty, nil", pkgs, selErr)
	}
	if _, selErr := plainIdx.Select([]string{"db"}); !errors.Is(selErr, capabilities.ErrUnknownBuilder) || !strings.Contains(selErr.Error(), "none") {
		t.Fatalf("plain Select([db]) = %v, want ErrUnknownBuilder with known: none", selErr)
	}

	singleLetter := valid + `  - import: github.com/golusoris/golusoris/x
    domain: x
    capabilities: [x.one]
    builder:
      name: a
      option: X
  - import: github.com/golusoris/golusoris/y
    domain: y
    capabilities: [y.one]
    builder:
      name: a-2
      option: Y
`
	singleIdx, err := capabilities.Parse([]byte(singleLetter))
	if err != nil {
		t.Fatalf("single-letter and hyphenated builder names: %v", err)
	}
	if got := singleIdx.BuilderNames(); !slices.Equal(got, []string{"a", "a-2"}) {
		t.Fatalf("BuilderNames() = %v, want [a a-2]", got)
	}
}

// TestBuilderSelectOrderAndDeduplication verifies requirement-first ordering, file order, and de-duplication.
func TestBuilderSelectOrderAndDeduplication(t *testing.T) {
	t.Parallel()
	idx, err := capabilities.Parse([]byte(validBuilderYAML))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	cases := []struct {
		name  string
		input []string
		want  []string
	}{
		{name: "empty slice", input: []string{}, want: []string{}},
		{name: "shared name orders requirement before dependent", input: []string{"db"}, want: []string{"db/pgx", "db/migrate"}},
		{name: "single requirement pulled ahead", input: []string{"jobs"}, want: []string{"db/pgx", "jobs"}},
		{name: "transitive diamond deduplicated in order", input: []string{"outbox"}, want: []string{"db/pgx", "db/migrate", "jobs", "outbox"}},
		{name: "duplicate choices and reverse argument order follow file order", input: []string{"jobs", "authz", "jobs"}, want: []string{"authz", "db/pgx", "jobs"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pkgs, selErr := idx.Select(tc.input)
			if selErr != nil {
				t.Fatalf("Select(%v): %v", tc.input, selErr)
			}
			if got := packageImports(pkgs); !slices.Equal(got, tc.want) {
				t.Fatalf("Select(%v) = %v, want %v", tc.input, got, tc.want)
			}
		})
	}
}

// TestBuilderSelectUnknownListsKnownNames verifies that unknown module errors list every known builder name.
func TestBuilderSelectUnknownListsKnownNames(t *testing.T) {
	t.Parallel()
	idx, err := capabilities.Parse([]byte(validBuilderYAML))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	for _, bad := range []string{"unknown", ""} {
		_, selErr := idx.Select([]string{"db", bad})
		if !errors.Is(selErr, capabilities.ErrUnknownBuilder) {
			t.Fatalf("Select(%q) error = %v, want ErrUnknownBuilder", bad, selErr)
		}
		for _, known := range []string{"authz", "db", "jobs", "outbox"} {
			if !strings.Contains(selErr.Error(), known) {
				t.Fatalf("Select(%q) error %q missing known name %q", bad, selErr.Error(), known)
			}
		}
	}
}

// TestBuilderValidationRejectsNamesAndIdentifiers verifies name and Go-identifier rejection rules.
func TestBuilderValidationRejectsNamesAndIdentifiers(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		block string
	}{
		{"empty name", "      name: \"\"\n      option: Module\n"},
		{"uppercase first letter", "      name: Db\n      option: Module\n"},
		{"uppercase name", "      name: DB\n      option: Module\n"},
		{"digit-leading name", "      name: 8k8s\n      option: Module\n"},
		{"hyphen-leading name", "      name: -db\n      option: Module\n"},
		{"underscore name", "      name: auth_oidc\n      option: Module\n"},
		{"missing option", "      name: svc\n"},
		{"unexported option", "      name: svc\n      option: module\n"},
		{"qualified option", "      name: svc\n      option: pkg.Module\n"},
		{"keyword option", "      name: svc\n      option: func\n"},
		{"exported qualified option", "      name: svc\n      option: Pkg.Module\n"},
		{"unexported readiness", "      name: svc\n      option: Module\n      readiness: readinessModule\n"},
		{"invalid readiness ident", "      name: svc\n      option: Module\n      readiness: a.B\n"},
		{"unexported supply", "      name: svc\n      option: Module\n      supply: [options]\n"},
		{"duplicate supply", "      name: svc\n      option: Module\n      supply: [Options, Options]\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assertInvalidWithImport(t, withTargetBuilder(tc.block), targetBuilderImport)
		})
	}
}

// TestBuilderValidationRejectsConfigAndMigrations verifies config path, duplicate, and migration rules.
func TestBuilderValidationRejectsConfigAndMigrations(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		block string
	}{
		{"empty migrations", "      name: svc\n      option: Module\n      migrations: {}\n"},
		{"both fs and func", "      name: svc\n      option: Module\n      migrations: {fs: MigrationsFS, func: Migrate}\n"},
		{"unexported migrations fs", "      name: svc\n      option: Module\n      migrations: {fs: migrationsFS}\n"},
		{"unexported migrations func", "      name: svc\n      option: Module\n      migrations: {func: migrate}\n"},
		{"undotted compound key", "      name: svc\n      option: Module\n      config:\n        compound: [issuer_url]\n"},
		{"uppercase compound key", "      name: svc\n      option: Module\n      config:\n        compound: [auth.Issuer_url]\n"},
		{"hyphenated compound key", "      name: svc\n      option: Module\n      config:\n        compound: [auth-oidc.issuer_url]\n"},
		{"duplicate compound key", "      name: svc\n      option: Module\n      config:\n        compound: [a.b_c, a.b_c]\n"},
		{"malformed config key", "      name: svc\n      option: Module\n      config:\n        keys: [NoDot]\n"},
		{"config key with an uppercase tail", "      name: svc\n      option: Module\n      config:\n        keys: [svc.addR]\n"},
		{"config key with a hyphenated tail", "      name: svc\n      option: Module\n      config:\n        keys: [svc.addr-x]\n"},
		{"config key starting with a digit", "      name: svc\n      option: Module\n      config:\n        keys: [8svc.addr]\n"},
		{"duplicate config key", "      name: svc\n      option: Module\n      config:\n        keys: [svc.addr, svc.addr]\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assertInvalidWithImport(t, withTargetBuilder(tc.block), targetBuilderImport)
		})
	}
}

// TestBuilderValidationRejectsRequiresAndCycles verifies requirement resolution, self-reference, and cycle refusal.
func TestBuilderValidationRejectsRequiresAndCycles(t *testing.T) {
	t.Parallel()
	twoCycle := strings.Replace(
		withTargetBuilder("      name: svc\n      option: Module\n      requires: [db.postgres]\n"),
		"      option: Module\n",
		"      option: Module\n      requires: [app.svc]\n",
		1,
	)
	threeCycle := "version: 1\nframework: github.com/golusoris/golusoris\npackages:\n" +
		"  - import: github.com/golusoris/golusoris/a\n    domain: a\n    capabilities: [a.cap]\n    builder: {name: a, option: Module, requires: [b.cap]}\n" +
		"  - import: github.com/golusoris/golusoris/b\n    domain: b\n    capabilities: [b.cap]\n    builder: {name: b, option: Module, requires: [c.cap]}\n" +
		"  - import: github.com/golusoris/golusoris/c\n    domain: c\n    capabilities: [c.cap]\n    builder: {name: c, option: Module, requires: [a.cap]}\n"
	cases := []struct {
		name       string
		src        string
		wantImport string
	}{
		{"duplicate requires", withTargetBuilder("      name: svc\n      option: Module\n      requires: [db.postgres, db.postgres]\n"), targetBuilderImport},
		{"malformed requires", withTargetBuilder("      name: svc\n      option: Module\n      requires: [BadKey]\n"), targetBuilderImport},
		{"self requires", withTargetBuilder("      name: svc\n      option: Module\n      requires: [app.svc]\n"), targetBuilderImport},
		{"unknown requires", withTargetBuilder("      name: svc\n      option: Module\n      requires: [missing.cap]\n"), targetBuilderImport},
		{"requires non-builder package", withTargetBuilder("      name: svc\n      option: Module\n      requires: [core.plain]\n"), targetBuilderImport},
		{"two-package requires cycle", twoCycle, "github.com/golusoris/golusoris/db/pgx"},
		{"three-package requires cycle", threeCycle, "github.com/golusoris/golusoris/a"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assertInvalidWithImport(t, tc.src, tc.wantImport)
		})
	}
}

// TestBuilderValidationNamesRequiresFault verifies that a bad requirement is reported for its own fault.
func TestBuilderValidationNamesRequiresFault(t *testing.T) {
	t.Parallel()
	for requires, want := range map[string]string{
		"app.svc":     `cannot require own capability "app.svc"`,
		"BadKey":      `requires "BadKey" is not a valid capability key`,
		"missing.cap": `requires "missing.cap" without a builder provider`,
	} {
		_, err := capabilities.Parse([]byte(withTargetBuilder("      name: svc\n      option: Module\n      requires: [" + requires + "]\n")))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Parse(requires %s) error = %v, want %q", requires, err, want)
		}
	}
	second := strings.Replace(withTargetBuilder("      name: svc\n      option: Module\n      requires: [app.extra]\n"), "[app.svc]", "[app.svc, app.extra]", 1)
	if _, err := capabilities.Parse([]byte(second)); err == nil || !strings.Contains(err.Error(), `cannot require own capability "app.extra"`) {
		t.Errorf("Parse(requires its second capability) error = %v, want its own fault", err)
	}
}

// TestBuilderSelectExpandsRequirements verifies file order across transitive requirements and every provider of a key.
func TestBuilderSelectExpandsRequirements(t *testing.T) {
	t.Parallel()
	const head = "version: 1\nframework: github.com/golusoris/golusoris\npackages:\n"
	entry := func(name, capability, requires string) string {
		return "  - import: github.com/golusoris/golusoris/" + name + "\n    domain: " + name +
			"\n    capabilities: [" + capability + "]\n    builder: {name: " + name + ", option: Module, requires: [" + requires + "]}\n"
	}
	for _, tc := range []struct {
		name   string
		src    string
		choose []string
		want   []string
	}{
		{
			"transitive requirement keeps file order",
			entry("a", "a.cap", "") + entry("b", "b.cap", "") + entry("c", "c.cap", "a.cap") + entry("d", "d.cap", "c.cap"),
			[]string{"b", "d"},
			[]string{"a", "b", "c", "d"},
		},
		{
			"provider by its second capability",
			entry("a", "a.cap, x.cap", "") + entry("b", "b.cap", "x.cap"),
			[]string{"b"},
			[]string{"a", "b"},
		},
		{
			"every provider of a required key",
			entry("a", "x.cap", "") + entry("b", "x.cap", "") + entry("c", "c.cap", "x.cap"),
			[]string{"c"},
			[]string{"a", "b", "c"},
		},
	} {
		idx, err := capabilities.Parse([]byte(head + tc.src))
		if err != nil {
			t.Fatalf("%s: Parse: %v", tc.name, err)
		}
		pkgs, err := idx.Select(tc.choose)
		if err != nil {
			t.Fatalf("%s: Select: %v", tc.name, err)
		}
		if got := packageImports(pkgs); !slices.Equal(got, tc.want) {
			t.Errorf("%s: Select(%v) = %v, want %v", tc.name, tc.choose, got, tc.want)
		}
	}
}

// TestBuilderSelectIgnoresRequiresOrder verifies that independent requirements keep file order however they are listed.
func TestBuilderSelectIgnoresRequiresOrder(t *testing.T) {
	t.Parallel()
	src := "version: 1\nframework: github.com/golusoris/golusoris\npackages:\n" +
		"  - import: github.com/golusoris/golusoris/c\n    domain: c\n    capabilities: [c.cap]\n    builder: {name: c, option: Module, requires: [b.cap, a.cap]}\n" +
		"  - import: github.com/golusoris/golusoris/a\n    domain: a\n    capabilities: [a.cap]\n    builder: {name: a, option: Module}\n" +
		"  - import: github.com/golusoris/golusoris/b\n    domain: b\n    capabilities: [b.cap]\n    builder: {name: b, option: Module}\n"
	idx, err := capabilities.Parse([]byte(src))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	pkgs, err := idx.Select([]string{"c"})
	if err != nil {
		t.Fatalf("Select: %v", err)
	}
	if got, want := packageImports(pkgs), []string{"a", "b", "c"}; !slices.Equal(got, want) {
		t.Fatalf("Select([c]) = %v, want %v", got, want)
	}
}

// builderIndex parses one single-capability builder package per entry; an entry reads "import name requires".
func builderIndex(t *testing.T, entries ...string) *capabilities.Index {
	t.Helper()
	var src strings.Builder
	src.WriteString("version: 1\nframework: github.com/golusoris/golusoris\npackages:\n")
	for _, entry := range entries {
		f := strings.SplitN(entry, " ", 3)
		src.WriteString("  - import: github.com/golusoris/golusoris/" + f[0] + "\n    domain: " + f[0] +
			"\n    capabilities: [" + f[0] + ".cap]\n    builder: {name: " + f[1] + ", option: Module, requires: [" + f[2] + "]}\n")
	}
	idx, err := capabilities.Parse([]byte(src.String()))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return idx
}

// TestBuilderNamesAreSorted declares names in reverse, so map order cannot pass for sorted order.
func TestBuilderNamesAreSorted(t *testing.T) {
	t.Parallel()
	want := strings.Split("abcdefghijklmnop", "")
	entries := make([]string, 0, len(want))
	for _, name := range slices.Backward(want) {
		entries = append(entries, name+" "+name+" ")
	}
	if got := builderIndex(t, entries...).BuilderNames(); !slices.Equal(got, want) {
		t.Fatalf("BuilderNames() = %v, want %v", got, want)
	}
}

// TestBuilderSelectReachesEveryPackage covers selections that a shortcut in the walk would cut short.
func TestBuilderSelectReachesEveryPackage(t *testing.T) {
	t.Parallel()
	dense := strings.Split("abcdefgh", "")
	denseEntries := make([]string, 0, len(dense))
	for i, name := range dense {
		requires := make([]string, 0, i)
		for _, earlier := range dense[:i] {
			requires = append(requires, earlier+".cap")
		}
		denseEntries = append(denseEntries, name+" "+name+" "+strings.Join(requires, ", "))
	}
	slices.Reverse(denseEntries) // the walk from the first package then follows every edge
	for _, tc := range []struct {
		name    string
		entries []string
		choose  []string
		want    []string
	}{
		{"shared name selects independent packages", []string{"a s ", "b s ", "c other "}, []string{"s"}, []string{"a", "b"}},
		{
			"repeated name keeps file order",
			[]string{"a first ", "b second ", "c third a.cap", "d fourth c.cap"},
			append(slices.Repeat([]string{"fourth"}, 9), "second"),
			[]string{"a", "b", "c", "d"},
		},
		{"every package requires all later ones", denseEntries, []string{"h"}, dense},
	} {
		pkgs, err := builderIndex(t, tc.entries...).Select(tc.choose)
		if err != nil {
			t.Fatalf("%s: Select: %v", tc.name, err)
		}
		if got := packageImports(pkgs); !slices.Equal(got, tc.want) {
			t.Errorf("%s: Select(%v) = %v, want %v", tc.name, tc.choose, got, tc.want)
		}
	}
}

// TestBuilderSelectRefusesUnresolvedIndex covers an index built in code, which Parse never checked.
func TestBuilderSelectRefusesUnresolvedIndex(t *testing.T) {
	t.Parallel()
	idx := &capabilities.Index{Packages: []capabilities.Package{{
		Import:  targetBuilderImport,
		Builder: &capabilities.Builder{Name: "svc", Option: "Module", Requires: []string{"missing.cap"}},
	}}}
	if pkgs, err := idx.Select([]string{"svc"}); !errors.Is(err, capabilities.ErrInvalid) || pkgs != nil {
		t.Fatalf("Select() = %v, %v; want ErrInvalid", pkgs, err)
	}
}
