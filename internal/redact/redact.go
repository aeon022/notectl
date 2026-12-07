// Package redact blanks credentials in note text before it leaves through MCP,
// so a keyword search does not hand a stored password to a model.
package redact

import (
	"regexp"
	"strings"
)

const Mark = "[redacted]"

var (
	// "PW: x", "**Passwort:** x", "WLAN-Kennwort = x", "API key: x"
	labelled = regexp.MustCompile(`(?i)((?:passwor[dt]|kennwort|passphrase|(?:^|[^\p{L}])(?:pw|pin|secret|token|api[_ -]?key))\**[ \t]*[:=]\**[ \t]*)([^\s*].*)$`)
	// the label alone, value on the following line
	dangling = regexp.MustCompile(`(?i)(?:passwor[dt]|kennwort|passphrase|(?:^|[^\p{L}])(?:pw|pin|secret|token|api[_ -]?key))\**[ \t]*:\**[ \t]*$`)
	// well-known token shapes anywhere
	tokens = regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|sk-[A-Za-z0-9_-]{20,}|AKIA[0-9A-Z]{16})`)
)

func Text(s string) string {
	lines := strings.Split(s, "\n")
	next := false
	for i, l := range lines {
		if next && strings.TrimSpace(l) != "" {
			lines[i], next = Mark, false
			continue
		}
		if labelled.MatchString(l) {
			l = labelled.ReplaceAllString(l, "${1}"+Mark)
		} else if dangling.MatchString(l) {
			next = true
		}
		lines[i] = tokens.ReplaceAllString(l, Mark)
	}
	return strings.Join(lines, "\n")
}
