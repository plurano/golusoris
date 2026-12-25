// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package migrate

import "strings"

// sqlScanner splits migration text into statements, dropping comments and keeping quoted text intact.
// It refuses what it cannot read safely: dollar quotes, backslashes in string literals,
// unterminated quotes and unterminated comments.
type sqlScanner struct {
	src   string
	pos   int
	cur   strings.Builder
	stmts []string
}

// splitStatements returns the comment-free, trimmed, non-empty statements of src; ok is false on text it refuses.
func splitStatements(src string) ([]string, bool) {
	s := &sqlScanner{src: src}
	for steps := 0; s.pos < len(s.src); steps++ {
		if steps > len(s.src) || !s.step() {
			return nil, false
		}
	}
	s.flush()
	return s.stmts, true
}

// step consumes one token: a comment, a quoted run, a statement end or one plain byte.
func (s *sqlScanner) step() bool {
	rest := s.src[s.pos:]
	switch c := rest[0]; {
	case strings.HasPrefix(rest, "--"):
		return s.skipLineComment()
	case strings.HasPrefix(rest, "/*"):
		return s.skipBlockComment()
	case c == '\'' || c == '"':
		return s.copyQuoted(c)
	case c == '$' && !s.afterIdentifierByte():
		return false
	case c == ';':
		s.flush()
		s.pos++
	default:
		s.cur.WriteByte(c)
		s.pos++
	}
	return true
}

// afterIdentifierByte reports whether the byte before pos continues an identifier, where $ is a plain byte.
func (s *sqlScanner) afterIdentifierByte() bool {
	if s.pos == 0 {
		return false
	}
	c := s.src[s.pos-1]
	return c == '_' || c == '$' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// skipLineComment drops text up to the line end, CR or LF as in PostgreSQL's lexer; the comment separates tokens
// like a space.
func (s *sqlScanner) skipLineComment() bool {
	end := strings.IndexAny(s.src[s.pos:], "\r\n")
	if end < 0 {
		end = len(s.src) - s.pos
	}
	s.pos += end
	s.cur.WriteByte(' ')
	return true
}

// skipBlockComment drops a block comment; PostgreSQL nests them, so depth is counted.
func (s *sqlScanner) skipBlockComment() bool {
	depth := 0
	for steps := 0; s.pos < len(s.src) && steps <= len(s.src); steps++ {
		rest := s.src[s.pos:]
		switch {
		case strings.HasPrefix(rest, "/*"):
			depth++
			s.pos += 2
		case strings.HasPrefix(rest, "*/"):
			depth--
			s.pos += 2
			if depth == 0 {
				s.cur.WriteByte(' ')
				return true
			}
		default:
			s.pos++
		}
	}
	return false
}

// copyQuoted copies a quoted run whose doubled quote is the only escape; a backslash in a string literal refuses.
func (s *sqlScanner) copyQuoted(quote byte) bool {
	for end := s.pos + 1; end < len(s.src); end++ {
		switch c := s.src[end]; {
		case c == '\\' && quote == '\'':
			return false
		case c != quote:
			continue
		case end+1 < len(s.src) && s.src[end+1] == quote:
			end++
		default:
			s.cur.WriteString(s.src[s.pos : end+1])
			s.pos = end + 1
			return true
		}
	}
	return false
}

// flush ends the current statement.
func (s *sqlScanner) flush() {
	if stmt := strings.TrimSpace(s.cur.String()); stmt != "" {
		s.stmts = append(s.stmts, stmt)
	}
	s.cur.Reset()
}
