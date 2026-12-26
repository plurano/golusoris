# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

# Prints file:line of every statement that runs bash, sh or python3 and discards its stdout.
# Input: shell test suites. policy-test_test.sh holds one case per condition.

# Matches direct bash, sh, or python3 statements that discard stdout without saving exit status.
function is_discarded_interpreter(s,    redir) {
	redir = "([1&])?>[ \t]*/dev/null"
	if (s !~ "(^|[ \t])" redir "([ \t);]|$)") {
		return 0
	}
	if (s ~ /\|\|[ \t]*[A-Za-z_][A-Za-z0-9_]*=(\$\?|"\$\?")[ \t]*$/) {
		return 0
	}
	sub(/^[ \t]+/, "", s)
	sub(/^\([ \t]*cd([ \t]+[^ \t&]+)+[ \t]*&&[ \t]*/, "", s)
	while (sub("^([A-Za-z_][A-Za-z0-9_]*=[^ \t]*|" redir "|2>&1)[ \t]+", "", s)) {}
	if (sub(/^env[ \t]+/, "", s)) {
		while (sub("^((-[uCSaP]|--(unset|chdir|split-string|argv0))[ \t]+[^ \t]+|-[^ \t]*|[A-Za-z_][A-Za-z0-9_]*=[^ \t]*|" redir "|2>&1)[ \t]+", "", s)) {}
	}
	return s ~ /^(bash|sh|python3)([ \t);]|$)/
}
{
	if (in_heredoc) {
		check = $0
		if (heredoc_tabs) {
			sub(/^\t+/, "", check)
		}
		if (check == heredoc_end) {
			in_heredoc = 0
		}
		next
	}
	len = length($0)
	line_out = ""
	continued = 0
	for (i = 1; i <= len; i++) {
		c = substr($0, i, 1)
		if (quote != "") {
			if (c == "\\" && quote != "\047") {
				i++
				line_out = line_out "_"
			} else if (c == substr(quote, length(quote), 1)) {
				quote = ""
				line_out = line_out c
			} else {
				if (c ~ /[ \t]/) {
					c = "_"
				}
				line_out = line_out c
			}
		} else if (substr($0, i, 2) == "$\047") {
			quote = "$\047"
			line_out = line_out "$\047"
			i++
		} else if (c == "\047" || c == "\"") {
			quote = c
			line_out = line_out c
		} else if (c == "\\") {
			if (i == len) {
				continued = 1
			} else {
				i++
				line_out = line_out "_"
			}
		} else if (c == "#" && (i == 1 || substr($0, i - 1, 1) ~ /[ \t]/)) {
			break
		} else if (substr($0, i, 2) == "<<") {
			if (substr($0, i + 2, 1) == "<") {
				line_out = line_out "<<<"
				i += 2
			} else {
				if (substr($0, i + 2, 1) == "-") {
					heredoc_tabs = 1
					i += 3
				} else {
					heredoc_tabs = 0
					i += 2
				}
				while (i <= len && substr($0, i, 1) ~ /[ \t]/) {
					i++
				}
				delim = ""
				while (i <= len && substr($0, i, 1) !~ /[ \t;|&<>()]/) {
					dc = substr($0, i, 1)
					if (dc !~ /[\047"\\]/) {
						delim = delim dc
					}
					i++
				}
				i--
				heredoc_end = delim
				pending_heredoc = 1
				line_out = line_out "<<" delim
			}
		} else {
			line_out = line_out c
		}
	}
	if (stmt_line == 0 && (line_out != "" || continued)) {
		stmt_line = FNR
	}
	stmt = stmt line_out
	if (continued || quote != "") {
		next
	}
	if (pending_heredoc) {
		in_heredoc = 1
		pending_heredoc = 0
	}
	if (is_discarded_interpreter(stmt)) {
		printf "%s:%d:%s\n", FILENAME, stmt_line, stmt
		found = 1
	}
	stmt = ""
	stmt_line = 0
}
END {
	exit found ? 1 : 0
}
