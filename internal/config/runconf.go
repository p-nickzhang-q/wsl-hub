package config

import (
	"strings"
	"unicode"
)

// ExtraRule is one `program=args` entry from run-selector's config.conf.
type ExtraRule struct {
	Key  string // lower-cased program name (display name or command basename)
	Args string // raw argument string
}

// ParseRunConf parses config.conf content: `program=args` per line, `#`
// comments and blank lines ignored.
func ParseRunConf(text string) []ExtraRule {
	var rules []ExtraRule
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		idx := strings.Index(line, "=")
		if idx <= 0 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(line[:idx]))
		args := strings.TrimSpace(line[idx+1:])
		if key == "" {
			continue
		}
		rules = append(rules, ExtraRule{Key: key, Args: args})
	}
	return rules
}

// MatchExtra finds extra arguments for any of the supplied names (display
// name, command basename, ...), case-insensitively. All matching rules are
// concatenated in file order.
func MatchExtra(rules []ExtraRule, names ...string) (args []string, raw string, ok bool) {
	var joined []string
	for _, r := range rules {
		for _, n := range names {
			n = strings.TrimSpace(n)
			if n == "" {
				continue
			}
			if strings.EqualFold(r.Key, n) {
				if r.Args != "" {
					joined = append(joined, r.Args)
				}
				ok = true
				break
			}
		}
	}
	if !ok {
		return nil, "", false
	}
	raw = strings.Join(joined, " ")
	return SplitArgs(raw), raw, true
}

// UpsertRunConf replaces the value for key (case-insensitive) or appends a
// new `key=value` line. Comment and unrelated lines are preserved verbatim.
func UpsertRunConf(text, key, args string) string {
	key = strings.TrimSpace(key)
	if key == "" {
		return text
	}
	lines := strings.SplitAfter(text, "\n")
	replaced := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(strings.TrimSuffix(line, "\n"))
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		idx := strings.Index(trimmed, "=")
		if idx <= 0 {
			continue
		}
		origKey := strings.TrimSpace(trimmed[:idx])
		if strings.EqualFold(origKey, key) {
			ending := ""
			if strings.HasSuffix(line, "\n") {
				ending = "\n"
			}
			lines[i] = origKey + "=" + args + ending
			replaced = true
		}
	}
	out := strings.Join(lines, "")
	if replaced {
		return out
	}
	if out != "" && !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	out += key + "=" + args + "\n"
	return out
}

// HasRule reports whether config.conf already names key.
func HasRule(rules []ExtraRule, key string) bool {
	key = strings.TrimSpace(key)
	for _, r := range rules {
		if strings.EqualFold(r.Key, key) {
			return true
		}
	}
	return false
}

// SplitArgs splits a command/argument string into tokens, honouring single
// quotes, double quotes and backslash escapes. It performs no shell expansion.
func SplitArgs(s string) []string {
	var (
		out     []string
		cur     strings.Builder
		inToken bool
		quote   rune
		escaped bool
	)
	flush := func() {
		if inToken {
			out = append(out, cur.String())
			cur.Reset()
			inToken = false
		}
	}
	for _, r := range s {
		switch {
		case escaped:
			cur.WriteRune(r)
			inToken = true
			escaped = false
		case r == '\\' && quote != '\'':
			escaped = true
			inToken = true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
			inToken = true
		case unicode.IsSpace(r):
			flush()
		default:
			cur.WriteRune(r)
			inToken = true
		}
	}
	if escaped {
		cur.WriteRune('\\')
	}
	flush()
	return out
}
