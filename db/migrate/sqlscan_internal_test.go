// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package migrate

import (
	"slices"
	"testing"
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
