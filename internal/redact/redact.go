// Package redact blanks credentials in note text before it leaves through MCP,
// so a keyword search does not hand a stored password to a model.
package redact

import (
	"regexp"
	"strings"
)

const Mark = "[redacted]"

const label = `(?:passwor[dt]|kennwort|passphrase|zugangsdaten|credentials|(?:^|[^\p{L}])(?:pass|pwd|pw|pin|secret|token|api[_ -]?key|apikey))`

var (
	// "PW: x", "**Passwort:** x", "| Passwort | x |", "\"apiKey\": \"x\"", "Pass - x", "Kennwort lautet x"
	labelled = regexp.MustCompile(`(?i)(` + label + `["'*]*(?:[ \t]*[:=|]|[ \t]+[-–][ \t]|[ \t]+(?:lautet|ist|is)[ \t])[ \t*|]*)([^\s*|].*)$`)
	// "PIN 1234"
	pin = regexp.MustCompile(`(?i)((?:^|[^\p{L}])pin[ \t]+)\d{4,8}\b`)
	// the label alone on its line, the value follows
	dangling = regexp.MustCompile(`(?i)(?:` + label + `["'*]*[ \t]*:\**|^[#>\-* \t]*(?:passwor[dt]|kennwort|passphrase|zugangsdaten)\**)[ \t]*$`)
	// well-known token shapes anywhere
	tokens = regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|sk-[A-Za-z0-9_-]{20,}|AKIA[0-9A-Z]{16}|AIza[0-9A-Za-z_-]{35}|polar_[a-z]{2,3}_[A-Za-z0-9]{20,}|xox[abprs]-[A-Za-z0-9-]{10,}|eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,})`)
)

func Text(s string) string {
	lines := strings.Split(s, "\n")
	next, fenced := false, false
	for i, l := range lines {
		fence := strings.HasPrefix(strings.TrimSpace(l), "```")
		switch {
		case fenced:
			if fence {
				fenced = false
			} else {
				lines[i] = Mark
			}
			continue
		case next && fence:
			next, fenced = false, true
			continue
		case next && strings.TrimSpace(l) != "":
			lines[i], next = Mark, false
			continue
		}
		if labelled.MatchString(l) {
			l = labelled.ReplaceAllString(l, "${1}"+Mark)
		} else if dangling.MatchString(l) {
			next = true
		}
		l = pin.ReplaceAllString(l, "${1}"+Mark)
		lines[i] = tokens.ReplaceAllString(l, Mark)
	}
	return strings.Join(lines, "\n")
}
