// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package capabilities_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/plurano/golusoris/core/capabilities"
)

const valid = `version: 1
framework: github.com/plurano/golusoris
builder_kits: [golusoris/golusoris, golusoris/goenvoy]
modules:
  - github.com/plurano/golusoris/core
packages:
  - import: github.com/plurano/golusoris/core/config
    module: github.com/plurano/golusoris/core
    domain: config
    capabilities: [config.loader, config.env]
    description: koanf-backed configuration
    replaces: [github.com/spf13/viper]
  - import: github.com/plurano/golusoris/db/pgx
    domain: db
    capabilities: [db.postgres]
    status: stable
    replaces: [github.com/jackc/pgx, github.com/lib/pq, github.com/spf13/viper]
`

// checkCapabilitiesAndKeys checks the lookup by capability and the sorted key list.
func checkCapabilitiesAndKeys(t *testing.T, idx *capabilities.Index) {
	t.Helper()
	if !idx.Covers("db.postgres") || idx.Covers("db.orm") {
		t.Fatal("Covers mismatch")
	}
	by := idx.ByCapability()
	if got := by["config.env"]; len(got) != 1 || got[0] != "github.com/plurano/golusoris/core/config" {
		t.Fatalf("ByCapability: %v", by)
	}
	if got := strings.Join(idx.Keys(), ","); got != "config.env,config.loader,db.postgres" {
		t.Fatalf("Keys: %s", got)
	}
}

// checkReplacements checks that a library with two providers lists both of them.
func checkReplacements(t *testing.T, idx *capabilities.Index) {
	t.Helper()
	legacyReplacements := requireLegacyReplacements(idx.Replacements)
	legacy := legacyReplacements()
	if got := legacy["github.com/spf13/viper"]; got != "github.com/plurano/golusoris/db/pgx" {
		t.Fatalf("legacy Replacements last provider = %q", got)
	}
	rep := idx.ReplacementCandidates()
	if got := rep["github.com/lib/pq"]; len(got) != 1 || got[0] != "github.com/plurano/golusoris/db/pgx" {
		t.Fatalf("Replacements: %v", rep)
	}
	if got := strings.Join(rep["github.com/spf13/viper"], ","); got != "github.com/plurano/golusoris/core/config,github.com/plurano/golusoris/db/pgx" {
		t.Fatalf("shared Replacements: %v", rep)
	}
	if len(rep) != 3 {
		t.Fatalf("Replacements keys: %v", rep)
	}
}

// checkLookupsAndKits checks the lookup by import path and the builder kit list.
func checkLookupsAndKits(t *testing.T, idx *capabilities.Index) {
	t.Helper()
	if p, ok := idx.Lookup("github.com/plurano/golusoris/db/pgx"); !ok || p.Domain != "db" {
		t.Fatalf("Lookup: %+v %v", p, ok)
	}
	if _, ok := idx.Lookup("nope"); ok {
		t.Fatal("Lookup of unknown import must fail")
	}
	if got := strings.Join(idx.BuilderKits, ","); got != "golusoris/golusoris,golusoris/goenvoy" {
		t.Fatalf("BuilderKits: %s", got)
	}
}

func TestParseValid(t *testing.T) {
	t.Parallel()
	idx, err := capabilities.Parse([]byte(valid))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	checkCapabilitiesAndKeys(t, idx)
	checkReplacements(t, idx)
	checkLookupsAndKits(t, idx)
}

func TestParseBuilderKitBounds(t *testing.T) {
	t.Parallel()
	kits := make([]string, capabilities.MaxBuilderKits)
	for i := range kits {
		kits[i] = fmt.Sprintf("o/k%d", i)
	}
	atLimit := strings.Replace(valid, "[golusoris/golusoris, golusoris/goenvoy]", "["+strings.Join(kits, ", ")+"]", 1)
	if _, err := capabilities.Parse([]byte(atLimit)); err != nil {
		t.Fatalf("%d builder kits: %v", capabilities.MaxBuilderKits, err)
	}
	overLimit := strings.Replace(atLimit, "[o/k0,", "[o/extra, o/k0,", 1)
	if _, err := capabilities.Parse([]byte(overLimit)); !errors.Is(err, capabilities.ErrInvalid) {
		t.Fatalf("%d builder kits: got %v want ErrInvalid", capabilities.MaxBuilderKits+1, err)
	}
	none := strings.Replace(valid, "builder_kits: [golusoris/golusoris, golusoris/goenvoy]\n", "", 1)
	if idx, err := capabilities.Parse([]byte(none)); err != nil || len(idx.BuilderKits) != 0 {
		t.Fatalf("no builder kits: %v %v", idx, err)
	}
}

func requireLegacyReplacements(replacements func() map[string]string) func() map[string]string {
	return replacements
}

// TestParseRejects verifies that each broken catalog is refused, with the expected error where the case names one.
func TestParseRejects(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		src  string
		want error
	}{
		{"wrong version", strings.Replace(valid, "version: 1", "version: 2", 1), capabilities.ErrSchemaVersion},
		{"missing framework", strings.Replace(valid, "framework: github.com/plurano/golusoris\n", "", 1), capabilities.ErrInvalid},
		{"duplicate import", valid + "  - import: github.com/plurano/golusoris/db/pgx\n    domain: db\n    capabilities: [db.x]\n", capabilities.ErrInvalid},
		{"foreign import", valid + "  - import: github.com/other/x\n    domain: x\n    capabilities: [x.y]\n", capabilities.ErrInvalid},
		{"sibling framework prefix", strings.Replace(valid, "github.com/plurano/golusoris/db/pgx", "github.com/plurano/golusoris-evil/db/pgx", 1), capabilities.ErrInvalid},
		{"no capabilities", valid + "  - import: github.com/plurano/golusoris/z\n    domain: z\n    capabilities: []\n", capabilities.ErrInvalid},
		{"bad key", valid + "  - import: github.com/plurano/golusoris/z\n    domain: z\n    capabilities: [NoDot]\n", capabilities.ErrInvalid},
		{"duplicate capability", strings.Replace(valid, "[db.postgres]", "[db.postgres, db.postgres]", 1), capabilities.ErrInvalid},
		{"duplicate replacement", strings.Replace(valid, "[github.com/jackc/pgx, github.com/lib/pq, github.com/spf13/viper]", "[github.com/jackc/pgx, github.com/lib/pq, github.com/lib/pq]", 1), capabilities.ErrInvalid},
		{"undeclared module", valid + "  - import: github.com/plurano/golusoris/z\n    module: github.com/plurano/golusoris/zz\n    domain: z\n    capabilities: [z.a]\n", capabilities.ErrInvalid},
		{"wrong module owner", strings.Replace(valid, "    domain: db\n    capabilities: [db.postgres]", "    module: github.com/plurano/golusoris/core\n    domain: db\n    capabilities: [db.postgres]", 1), capabilities.ErrInvalid},
		{"nested module omitted", strings.Replace(valid, "    module: github.com/plurano/golusoris/core\n    domain: config", "    domain: config", 1), capabilities.ErrInvalid},
		{"duplicate module", strings.Replace(valid, "modules:\n  - github.com/plurano/golusoris/core", "modules:\n  - github.com/plurano/golusoris/core\n  - github.com/plurano/golusoris/core", 1), capabilities.ErrInvalid},
		{"foreign module", strings.Replace(valid, "github.com/plurano/golusoris/core", "github.com/plurano/golusoris-evil/core", 1), capabilities.ErrInvalid},
		{"unknown status", valid + "  - import: github.com/plurano/golusoris/z\n    domain: z\n    capabilities: [z.a]\n    status: alpha\n", capabilities.ErrInvalid},
		{"merge marker status", strings.Replace(valid, "status: stable", "status: <<", 1), capabilities.ErrInvalid},
		{"list status", strings.Replace(valid, "status: stable", "status: [stable]", 1), nil},
		{"unknown field (strict yaml)", valid + "extra: 1\n", nil},
		{"builder kits not a list", strings.Replace(valid, "[golusoris/golusoris, golusoris/goenvoy]", "golusoris/golusoris", 1), nil},
		{"builder kit without owner", strings.Replace(valid, "golusoris/goenvoy]", "goenvoy]", 1), capabilities.ErrInvalid},
		{"builder kit with extra segment", strings.Replace(valid, "golusoris/goenvoy]", "golusoris/goenvoy/x]", 1), capabilities.ErrInvalid},
		{"builder kit dot-dot name", strings.Replace(valid, "golusoris/goenvoy]", "golusoris/..]", 1), capabilities.ErrInvalid},
		{"builder kit owner double hyphen", strings.Replace(valid, "golusoris/goenvoy]", "a--b/goenvoy]", 1), capabilities.ErrInvalid},
		{"duplicate builder kit", strings.Replace(valid, "golusoris/goenvoy]", "golusoris/golusoris]", 1), capabilities.ErrInvalid},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := capabilities.Parse([]byte(tc.src))
			if err == nil {
				t.Fatal("expected error")
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("got %v want %v", err, tc.want)
			}
		})
	}
}

// TestLoadRejectsMergeMarkerStatus verifies that an unquoted << is refused as a status.
func TestLoadRejectsMergeMarkerStatus(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), capabilities.FileName)
	if err := os.WriteFile(p, []byte(strings.Replace(valid, "status: stable", "status: <<", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := capabilities.Load(p); !errors.Is(err, capabilities.ErrInvalid) {
		t.Fatalf("got %v want ErrInvalid", err)
	}
}

// TestParseStatus verifies that a known, a null and a missing status still decode.
func TestParseStatus(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]capabilities.Status{
		"    status: beta\n": capabilities.StatusBeta, "    status: ~\n": "", "": "",
	} {
		idx, err := capabilities.Parse([]byte(strings.Replace(valid, "    status: stable\n", line, 1)))
		if err != nil {
			t.Fatalf("%q: %v", line, err)
		}
		if p, _ := idx.Lookup("github.com/plurano/golusoris/db/pgx"); p.Status != want {
			t.Fatalf("%q: got status %q, want %q", line, p.Status, want)
		}
	}
}

func TestLoad(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	p := filepath.Join(dir, capabilities.FileName)
	if err := os.WriteFile(p, []byte(valid), 0o600); err != nil {
		t.Fatal(err)
	}
	idx, err := capabilities.Load(p)
	if err != nil || len(idx.Packages) != 2 {
		t.Fatalf("Load: %v %+v", err, idx)
	}
	if _, err := capabilities.Load(filepath.Join(dir, "missing.yaml")); err == nil {
		t.Fatal("expected error for missing file")
	}
}
