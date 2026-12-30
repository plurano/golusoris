// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package migrate

import (
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

// TestConcurrentIndexBuilds pins which migrations the dirty repair treats as index-only.
func TestConcurrentIndexBuilds(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		sql  string
		want []indexBuild
	}{
		"one build with comments": {
			sql:  "-- note; not a statement\nCREATE INDEX CONCURRENTLY ix ON t (id); /* a; /* nested */ b */",
			want: []indexBuild{{name: "ix", table: "t"}},
		},
		"unique, if not exists, quoted name, schema table": {
			sql:  `create unique index concurrently if not exists "My""Ix" on only app.t(lower(name));`,
			want: []indexBuild{{name: `My"Ix`, table: "app.t"}},
		},
		"two builds, unquoted names fold": {
			sql:  "CREATE INDEX CONCURRENTLY Ix_A ON t (a);\nCREATE INDEX CONCURRENTLY ix_b ON t (b);",
			want: []indexBuild{{name: "ix_a", table: "t"}, {name: "ix_b", table: "t"}},
		},
		"literal keeps comment opener": {
			sql: "CREATE INDEX CONCURRENTLY ix ON t ((id + length('/*')));\nINSERT INTO audit VALUES (1);\n" +
				"DROP INDEX CONCURRENTLY ix;\nSELECT 1/0;\n-- */",
		},
		"quoted identifier keeps semicolon": {sql: `CREATE INDEX CONCURRENTLY "a;b" ON t (id); DELETE FROM t;`},
		"bare CR ends a comment":            {sql: "CREATE INDEX CONCURRENTLY ix ON t (id); -- note\rDELETE FROM t;"},
		"other statement":                   {sql: "CREATE INDEX CONCURRENTLY ix ON t (id); UPDATE t SET id = 1;"},
		"plain index":                       {sql: "CREATE INDEX ix ON t (id);"},
		"no index name":                     {sql: "CREATE INDEX CONCURRENTLY ON t (id);"},
		"dollar quote":                      {sql: "CREATE INDEX CONCURRENTLY ix ON t (id) WHERE note <> $$x$$;"},
		"backslash in literal":              {sql: `CREATE INDEX CONCURRENTLY ix ON t (id) WHERE note <> E'\'';`},
		"unterminated literal":              {sql: "CREATE INDEX CONCURRENTLY ix ON t (id) WHERE note <> 'x;"},
		"unterminated comment":              {sql: "CREATE INDEX CONCURRENTLY ix ON t (id); /* open"},
		"empty":                             {sql: "-- nothing\n;;"},
	} {
		got, ok := concurrentIndexBuilds(tc.sql)
		if ok != (tc.want != nil) || !slices.Equal(got, tc.want) {
			t.Errorf("%s: concurrentIndexBuilds = %v, %v; want %v", name, got, ok, tc.want)
		}
	}
}

// TestSplitStatementsIdentifierDollar: $ inside an identifier is a plain byte, not a dollar quote.
func TestSplitStatementsIdentifierDollar(t *testing.T) {
	t.Parallel()
	got, ok := splitStatements("CREATE INDEX CONCURRENTLY ix$1 ON t$x (id);")
	if !ok || len(got) != 1 {
		t.Fatalf("splitStatements = %q, %v; want one statement", got, ok)
	}
}

// TestNextDownBlocks pins which next-version down migrations keep the dirty error.
func TestNextDownBlocks(t *testing.T) {
	t.Parallel()
	builds := []indexBuild{{name: `My"Ix`, table: "t"}, {name: "ix_a", table: "t"}}
	for sql, want := range map[string]bool{
		`DROP INDEX CONCURRENTLY "My""Ix";`:                          true,
		`DROP INDEX CONCURRENTLY IF EXISTS app.IX_A CASCADE;`:        true,
		`DROP INDEX CONCURRENTLY U&"\0069\0078_a";`:                  true,
		`REINDEX INDEX CONCURRENTLY other;`:                          true,
		`CREATE INDEX CONCURRENTLY ix_a ON t (a);`:                   true,
		`DROP INDEX CONCURRENTLY other; DO $$ BEGIN END $$;`:         true,
		`DROP INDEX CONCURRENTLY other;`:                             false,
		`CREATE UNIQUE INDEX CONCURRENTLY other ON t (b);`:           false,
		`DROP INDEX ix_a; DROP TABLE other;`:                         false,
		`ALTER TABLE t ADD COLUMN note text DEFAULT 'concurrently';`: true,
	} {
		if got := nextDownBlocks(sql, builds); got != want {
			t.Errorf("nextDownBlocks(%q) = %v, want %v", sql, got, want)
		}
	}
}

// TestConcurrentIndexesOfNextDown: an oversized next down refuses the repair; an absent or unrelated one keeps it.
func TestConcurrentIndexesOfNextDown(t *testing.T) {
	t.Parallel()
	big := strings.Repeat("-- padding\n", maxMigrationBytes/10)
	for name, tc := range map[string]struct {
		up   string
		down string
		want bool
	}{
		"no next version":        {want: true},
		"unrelated down":         {down: "DROP TABLE other;", want: true},
		"down names index":       {down: "DROP INDEX CONCURRENTLY ix;", want: false},
		"unicode-escaped name":   {down: `DROP INDEX CONCURRENTLY U&"\0069\0078";`, want: false},
		"bare CR ends a comment": {down: "-- revert\rDROP INDEX CONCURRENTLY ix;", want: false},
		"other concurrent drop":  {down: "DROP INDEX CONCURRENTLY other;", want: true},
		"name aliasing at 63 bytes": {
			up:   "CREATE INDEX CONCURRENTLY " + strings.Repeat("i", 63) + " ON t (id);",
			down: "DROP INDEX CONCURRENTLY " + strings.Repeat("i", 64) + ";", want: false,
		},
		"oversized down": {down: big + "DROP TABLE other;", want: false},
	} {
		up := tc.up
		if up == "" {
			up = "CREATE INDEX CONCURRENTLY ix ON t (id);"
		}
		fsys := fstest.MapFS{"m/1_ix.up.sql": {Data: []byte(up)}}
		if tc.down != "" {
			fsys["m/2_next.up.sql"] = &fstest.MapFile{Data: []byte("SELECT 1;")}
			fsys["m/2_next.down.sql"] = &fstest.MapFile{Data: []byte(tc.down)}
		}
		src, err := openSource(fsys, "m")
		if err != nil {
			t.Fatal(err)
		}
		builds, err := (&Migrator{src: src}).concurrentIndexesOf(1)
		if err != nil || (len(builds) > 0) != tc.want {
			t.Errorf("%s: concurrentIndexesOf = %v, %v; want repair %v", name, builds, err, tc.want)
		}
	}
}

// TestClipIdentifier: names clip to 63 bytes on a UTF-8 boundary, as PostgreSQL does.
func TestClipIdentifier(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"short":                             "short",
		strings.Repeat("a", 64):             strings.Repeat("a", 63),
		strings.Repeat("a", 62) + "\u00e9x": strings.Repeat("a", 62),
	} {
		if got := clipIdentifier(in); got != want {
			t.Errorf("clipIdentifier(%q) = %q, want %q", in, got, want)
		}
	}
}
