// SPDX-FileCopyrightText: 2016 Matthias Kadenbach <https://github.com/mattes/migrate>
// SPDX-FileCopyrightText: 2018 Dale Hui <https://github.com/golang-migrate/migrate>
// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: MIT

package pgx5atomic

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database"
)

// AtomicStepMarker opts one migration file into the atomic step. It must be a
// line of its own among the comment lines before the first statement.
const AtomicStepMarker = "-- migrate:atomic-step"

// atomicStepSetting is a transaction-local setting the atomic batch sets first
// and reads back just before it writes the version. If the body ended the
// implicit transaction early, the setting is gone and the version row is
// written dirty, so a partial migration never looks clean.
const atomicStepSetting = "migrate.atomic_step"

// defaultStepTimeout bounds one migration body or atomic batch when
// x-statement-timeout is unset; a longer body sets x-statement-timeout.
const defaultStepTimeout = time.Hour

// maxLexBytes bounds the transaction-control scan of one migration body.
const maxLexBytes = 64 << 20

// ErrAtomicStepTransactionControl reports a marked body that would end the
// implicit transaction of the atomic step itself.
var ErrAtomicStepTransactionControl = errors.New("atomic step: migration body contains top-level transaction control")

// ErrAtomicStepMultiStatement reports x-atomic-step combined with
// x-multi-statement, which splits one file into several transactions.
var ErrAtomicStepMultiStatement = errors.New("x-atomic-step cannot be combined with x-multi-statement")

// ErrAtomicStepStringMode reports standard_conforming_strings off, under
// which the transaction-control scan would misread backslashes in strings.
var ErrAtomicStepStringMode = errors.New("atomic step: standard_conforming_strings must be on")

// hasAtomicStepMarker reports whether the leading comment block of body holds
// AtomicStepMarker on a line of its own.
func hasAtomicStepMarker(body string) bool {
	lines := strings.SplitN(body, "\n", 256)
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		switch {
		case trimmed == "":
			continue
		case trimmed == AtomicStepMarker:
			return true
		case strings.HasPrefix(trimmed, "--"):
			continue
		default:
			return false
		}
	}
	return false
}

// txControlKeywords are statement-leading keywords that end, open or split a
// transaction. PREPARE counts only as PREPARE TRANSACTION.
var txControlKeywords = map[string]bool{
	"ABORT": true, "BEGIN": true, "COMMIT": true, "END": true,
	"RELEASE": true, "ROLLBACK": true, "SAVEPOINT": true, "START": true,
}

// topLevelTxControl returns the first top-level transaction-control keyword
// of body, or "" when there is none. It skips comments, quoted strings,
// quoted identifiers and dollar-quoted bodies, so PL/pgSQL BEGIN ... END
// blocks inside DO $$ ... $$ do not count. The END of a SQL-standard
// BEGIN ATOMIC ... END body or of a CASE ... END expression is not top level.
func topLevelTxControl(body string) (string, error) {
	if len(body) > maxLexBytes {
		return "", fmt.Errorf("atomic step: migration body exceeds %d bytes", maxLexBytes)
	}
	lx := lexer{src: body, atStart: true}
	for lx.pos < len(lx.src) {
		kw, err := lx.next()
		if err != nil {
			return "", err
		}
		if kw != "" {
			return kw, nil
		}
	}
	return "", nil
}

type lexer struct {
	src         string
	pos         int
	atStart     bool
	caseDepth   int
	atomicDepth int
}

// next consumes one token and returns a transaction-control keyword when the
// token is one at the start of a statement.
func (l *lexer) next() (string, error) {
	if l.skipTrivia() {
		return "", nil
	}
	c := l.src[l.pos]
	switch {
	case strings.HasPrefix(l.src[l.pos:], "/*"):
		return "", l.skipBlockComment()
	case c == '\'':
		return "", l.skipQuoted('\'', l.escapeString())
	case c == '"':
		return "", l.skipQuoted('"', false)
	case c == '$':
		return "", l.skipDollar()
	case isIdentStart(c):
		return l.word(), nil
	default:
		l.pos++
		l.atStart = false
		return "", nil
	}
}

// skipTrivia consumes one semicolon, whitespace byte or line comment; a
// semicolon starts a new statement and closes any open CASE.
func (l *lexer) skipTrivia() bool {
	c := l.src[l.pos]
	switch {
	case c == ';':
		l.pos++
		l.atStart = true
		l.caseDepth = 0
	case strings.IndexByte(" \t\n\r\f\v", c) >= 0:
		l.pos++
	case strings.HasPrefix(l.src[l.pos:], "--"):
		l.skipLineComment()
	default:
		return false
	}
	return true
}

// skipLineComment skips a -- comment, which ends at a line feed or carriage return.
func (l *lexer) skipLineComment() {
	end := strings.IndexAny(l.src[l.pos:], "\n\r")
	if end < 0 {
		l.pos = len(l.src)
		return
	}
	l.pos += end + 1
}

// skipBlockComment skips a possibly nested /* ... */ comment.
func (l *lexer) skipBlockComment() error {
	depth := 0
	for l.pos < len(l.src) {
		switch {
		case strings.HasPrefix(l.src[l.pos:], "/*"):
			depth++
			l.pos += 2
		case strings.HasPrefix(l.src[l.pos:], "*/"):
			depth--
			l.pos += 2
			if depth == 0 {
				return nil
			}
		default:
			l.pos++
		}
	}
	return errors.New("atomic step: unterminated block comment")
}

// escapeString reports an E'...' literal, whose backslashes escape.
func (l *lexer) escapeString() bool {
	if l.pos == 0 {
		return false
	}
	p := l.src[l.pos-1]
	if p != 'E' && p != 'e' {
		return false
	}
	return l.pos < 2 || !isIdentCont(l.src[l.pos-2])
}

func (l *lexer) skipQuoted(q byte, backslash bool) error {
	l.atStart = false
	l.pos++
	for l.pos < len(l.src) {
		c := l.src[l.pos]
		switch {
		case backslash && c == '\\':
			l.pos += 2
		case c == q && l.pos+1 < len(l.src) && l.src[l.pos+1] == q:
			l.pos += 2
		case c == q:
			l.pos++
			return nil
		default:
			l.pos++
		}
	}
	return fmt.Errorf("atomic step: unterminated %c quote", q)
}

// skipDollar skips a $tag$ ... $tag$ body; a $1 parameter is one character.
func (l *lexer) skipDollar() error {
	l.atStart = false
	end := l.pos + 1
	for end < len(l.src) && l.src[end] != '$' && isIdentPart(l.src[end]) {
		end++
	}
	if end >= len(l.src) || l.src[end] != '$' || (end > l.pos+1 && isDigit(l.src[l.pos+1])) {
		l.pos++
		return nil
	}
	tag := l.src[l.pos : end+1]
	closeAt := strings.Index(l.src[end+1:], tag)
	if closeAt < 0 {
		return fmt.Errorf("atomic step: unterminated dollar quote %s", tag)
	}
	l.pos = end + 1 + closeAt + len(tag)
	return nil
}

// word consumes an identifier or keyword; as in PostgreSQL, a $ after the
// first character continues it, so no $tag$ starts inside an identifier.
func (l *lexer) word() string {
	start := l.pos
	for l.pos < len(l.src) && isIdentCont(l.src[l.pos]) {
		l.pos++
	}
	if l.closesNested(l.src[start:l.pos]) {
		l.atStart = false
		return ""
	}
	if !l.atStart {
		return ""
	}
	l.atStart = false
	kw := strings.ToUpper(l.src[start:l.pos])
	if kw == "PREPARE" && l.followedBy("TRANSACTION") {
		return "PREPARE TRANSACTION"
	}
	if txControlKeywords[kw] {
		return kw
	}
	return ""
}

// closesNested tracks CASE and BEGIN ATOMIC (BEGIN not at statement start)
// nesting and reports an END that closes one.
func (l *lexer) closesNested(w string) bool {
	switch {
	case strings.EqualFold(w, "CASE"):
		l.caseDepth++
	case strings.EqualFold(w, "BEGIN"):
		if !l.atStart && l.followedBy("ATOMIC") {
			l.atomicDepth++
		}
	case strings.EqualFold(w, "END"):
		return l.closeDepth()
	}
	return false
}

// closeDepth closes the innermost open CASE, else BEGIN ATOMIC body.
func (l *lexer) closeDepth() bool {
	switch {
	case l.caseDepth > 0:
		l.caseDepth--
	case l.atomicDepth > 0:
		l.atomicDepth--
	default:
		return false
	}
	return true
}

// followedBy reports whether the next word of the same statement, after
// whitespace and comments, is want; an unterminated comment fails the main scan.
func (l *lexer) followedBy(want string) bool {
	probe := lexer{src: l.src, pos: l.pos}
	if probe.skipGap() != nil {
		return false
	}
	rest := probe.src[probe.pos:]
	if len(rest) < len(want) || !strings.EqualFold(rest[:len(want)], want) {
		return false
	}
	return len(rest) == len(want) || !isIdentCont(rest[len(want)])
}

// skipGap skips whitespace and comments, stopping at a token or semicolon;
// PostgreSQL reads a comment as whitespace.
func (l *lexer) skipGap() error {
	for l.pos < len(l.src) && l.src[l.pos] != ';' {
		if strings.HasPrefix(l.src[l.pos:], "/*") {
			if err := l.skipBlockComment(); err != nil {
				return err
			}
		} else if !l.skipTrivia() {
			return nil
		}
	}
	return nil
}

func isIdentStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c >= 0x80
}

func isIdentPart(c byte) bool { return isIdentStart(c) || isDigit(c) }

// isIdentCont reports a byte that continues an unquoted identifier.
func isIdentCont(c byte) bool { return isIdentPart(c) || c == '$' }

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// atomicBatch builds the simple-protocol batch that runs body and writes
// version as clean in one implicit transaction. It returns the batch and the
// rune length of the prefix before body, for error positions.
func (p *Postgres) atomicBatch(body string, version int) (string, int) {
	table := quoteIdentifier(p.config.migrationsSchemaName) + `.` + quoteIdentifier(p.config.migrationsTableName)
	prefix := fmt.Sprintf("SELECT set_config('%s', '%d', true);", atomicStepSetting, version)
	// As in writeVersion, a clean nil version keeps no row; a dirty one does.
	suffix := fmt.Sprintf("\n;\nTRUNCATE %s;\nINSERT INTO %s (version, dirty) SELECT %d, d FROM (SELECT current_setting('%s', true) IS DISTINCT FROM '%d' AS d) s WHERE %d >= 0 OR d;",
		table, table, version, atomicStepSetting, version, version)
	return prefix + body + suffix, len([]rune(prefix))
}

// runAtomic runs body and the clean version write for version in one
// implicit transaction, then reads the version row back.
func (p *Postgres) runAtomic(body []byte, version int) error {
	if kw, err := topLevelTxControl(string(body)); err != nil {
		return database.Error{OrigErr: err, Err: "atomic step refused", Query: body}
	} else if kw != "" {
		return database.Error{OrigErr: ErrAtomicStepTransactionControl, Err: "atomic step refused: " + kw, Query: body}
	}
	batch, prefixLen := p.atomicBatch(string(body), version)
	if err := p.execStatement([]byte(batch), body, prefixLen); err != nil {
		return err
	}
	got, dirty, err := p.Version()
	if err != nil {
		return err
	}
	if dirty || got != version {
		return database.Error{
			OrigErr: ErrAtomicStepTransactionControl,
			Err:     fmt.Sprintf("atomic step for version %d ended its transaction early; recorded (version %d, dirty %v)", version, got, dirty),
			Query:   body,
		}
	}
	p.atomicDone, p.atomicVersion = true, version
	return nil
}

// atomicContext bounds one statement or atomic batch: x-statement-timeout,
// else defaultStepTimeout.
func (p *Postgres) atomicContext() (context.Context, context.CancelFunc) {
	return boundedContext(p.config.StatementTimeout, defaultStepTimeout)
}

// callContext bounds one bookkeeping call (lock, version row, table and setting checks):
// x-statement-timeout, else migrate.DefaultLockTimeout.
func (p *Postgres) callContext() (context.Context, context.CancelFunc) {
	return boundedContext(p.config.StatementTimeout, migrate.DefaultLockTimeout)
}

// boundedContext always carries a deadline: timeout when positive, else fallback.
func boundedContext(timeout, fallback time.Duration) (context.Context, context.CancelFunc) {
	if timeout <= 0 {
		timeout = fallback
	}
	return context.WithTimeout(context.Background(), timeout)
}

// atomicSetVersion handles SetVersion under AtomicStep. It reports false when
// the default write applies.
func (p *Postgres) atomicSetVersion(version int, dirty bool) bool {
	if dirty {
		p.atomicDone = false
		if version < database.NilVersion {
			p.atomicHasPending = false
			return false
		}
		p.atomicPending, p.atomicHasPending = version, true
		return true
	}
	if p.atomicDone && p.atomicVersion == version {
		p.atomicDone = false
		return true
	}
	p.atomicDone, p.atomicHasPending = false, false
	return false
}

// runPending runs the migration body for the stashed dirty version: a marked
// body in one atomic step, any other body after the dirty write as before.
func (p *Postgres) runPending(migration io.Reader) error {
	version := p.atomicPending
	p.atomicHasPending = false
	body, err := io.ReadAll(migration)
	if err != nil {
		return fmt.Errorf("pgx5atomic: read migration: %w", err)
	}
	if !hasAtomicStepMarker(string(body)) {
		if err := p.writeVersion(version, true); err != nil {
			return err
		}
		return p.runStatement(body)
	}
	if err := p.requireConformingStrings(); err != nil {
		return database.Error{OrigErr: err, Err: "atomic step refused", Query: body}
	}
	return p.runAtomic(body, version)
}

// requireConformingStrings refuses the atomic step unless plain string
// literals treat backslashes literally, as the scan assumes.
func (p *Postgres) requireConformingStrings() error {
	ctx, cancel := p.callContext()
	defer cancel()
	var mode string
	if err := p.conn.QueryRowContext(ctx, "SELECT current_setting('standard_conforming_strings')").Scan(&mode); err != nil {
		return fmt.Errorf("pgx5atomic: read standard_conforming_strings: %w", err)
	}
	if mode != "on" {
		return ErrAtomicStepStringMode
	}
	return nil
}

// AtomicStep reports whether this driver instance runs marked files in one
// atomic step, so a caller that asked for it can refuse a driver that would
// ignore the option.
func (p *Postgres) AtomicStep() bool { return p.config != nil && p.config.AtomicStep }
