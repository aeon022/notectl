// Package redact blanks credentials in note text before it leaves through MCP,
// so a keyword search does not hand a stored password to a model.
package redact

import (
	"regexp"
	"strings"
)

const Mark = "[redacted]"

const (
	strong = `(?:passw(?:or[dt]|örter)|kennwort|passphrase|zugangsdaten|credentials)`
	weak   = `(?:(?:^|[^\p{L}])(?:pass|pwd|pw|secret|token|api[_ -]?key|apikey))`
)

var (
	// "**Passwort:** x", "| Passwort | x |", "Passwort - x"
	labelledStrong = regexp.MustCompile(`(?i)(` + strong + `["'*]*(?:[ \t]*[:=|]|[ \t]+[-–][ \t])[ \t*|]*)([^\s*|].*)$`)
	// short labels only with : or =, they are ordinary words too
	labelledWeak = regexp.MustCompile(`(?i)(` + weak + `["'*]*[ \t]*[:=][ \t*]*)([^\s*].*)$`)
	// "Kennwort lautet x" — one word to the end of the line, not a sentence
	spoken = regexp.MustCompile(`(?i)(` + strong + `[ \t]+(?:lautet|ist|is)[ \t]+)\S+[ \t]*$`)
	// "PIN 1234", "PIN-Code: 1234"
	pin = regexp.MustCompile(`(?i)((?:^|[^\p{L}])pin(?:[- ]?code)?[ \t:=|]+)\d{4,8}\b`)
	// the label alone on its line, the value follows
	dangling = regexp.MustCompile(`(?i)(?:(?:` + strong + `|` + weak + `)["'*]*[ \t]*:\**|^[#>\-* \t]*` + strong + `\**)[ \t]*$`)
	// the line under a table header, with or without alignment colons
	delimiter = regexp.MustCompile(`^\s*\|[ \t]*:?-`)
	isStrong  = regexp.MustCompile(`(?i)` + strong)
	// well-known token shapes anywhere
	tokens = regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|sk-[A-Za-z0-9_-]{20,}|AKIA[0-9A-Z]{16}|AIza[0-9A-Za-z_-]{35}|polar_[a-z]{2,3}_[A-Za-z0-9]{20,}|xox[abprs]-[A-Za-z0-9-]{10,}|eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,})`)
)

func Text(s string) string {
	lines := strings.Split(s, "\n")
	next, fenced := false, false
	secret := map[int]bool{} // table columns headed by a password label
	for i, l := range lines {
		t := strings.TrimSpace(l)
		fence := strings.HasPrefix(t, "```")
		switch {
		case fenced:
			if fence {
				fenced = false
			} else {
				lines[i] = Mark
			}
			continue
		case next && fence:
			// only a block that closes again: never swallow the rest of a note
			next, fenced = false, closes(lines[i+1:])
			continue
		case next && t != "":
			lines[i], next = Mark, false
			continue
		}
		if !strings.HasPrefix(t, "|") {
			secret = map[int]bool{}
		} else if i+1 < len(lines) && delimiter.MatchString(lines[i+1]) {
			for c, cell := range strings.Split(l, "|") {
				if isStrong.MatchString(cell) {
					secret[c] = true
				}
			}
			continue
		} else if len(secret) > 0 {
			cells := strings.Split(l, "|")
			for c := range cells {
				if secret[c] && strings.Trim(cells[c], " -:") != "" {
					cells[c] = " " + Mark + " "
				}
			}
			l = strings.Join(cells, "|")
		}
		switch {
		case labelledStrong.MatchString(l):
			l = labelledStrong.ReplaceAllString(l, "${1}"+Mark)
		case labelledWeak.MatchString(l):
			l = labelledWeak.ReplaceAllString(l, "${1}"+Mark)
		case dangling.MatchString(l):
			next = true
		}
		l = spoken.ReplaceAllString(l, "${1}"+Mark)
		l = pin.ReplaceAllString(l, "${1}"+Mark)
		lines[i] = tokens.ReplaceAllString(l, Mark)
	}
	return strings.Join(lines, "\n")
}

func closes(rest []string) bool {
	for _, l := range rest {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			return true
		}
	}
	return false
}
