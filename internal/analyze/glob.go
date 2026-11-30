package analyze

import (
	"fmt"
	"regexp"
	"strings"
)

// Matcher matches repository-relative paths against glob patterns. It supports
// *, ?, character classes and ** (any number of path segments). A pattern with
// no slash matches a basename at any depth; a pattern ending in a slash matches
// everything below that directory.
type Matcher struct {
	raw []string
	re  []*regexp.Regexp
}

// CompileMatcher compiles exclude patterns.
func CompileMatcher(patterns []string) (*Matcher, error) {
	m := &Matcher{}
	for _, p := range patterns {
		expr, err := globToRegex(p)
		if err != nil {
			return nil, fmt.Errorf("exclude pattern %q: %w", p, err)
		}
		re, err := regexp.Compile(expr)
		if err != nil {
			return nil, fmt.Errorf("exclude pattern %q: %w", p, err)
		}
		m.raw = append(m.raw, p)
		m.re = append(m.re, re)
	}
	return m, nil
}

// Match reports whether path matches any pattern.
func (m *Matcher) Match(path string) bool {
	if m == nil {
		return false
	}
	for _, re := range m.re {
		if re.MatchString(path) {
			return true
		}
	}
	return false
}

// Patterns returns the original patterns.
func (m *Matcher) Patterns() []string {
	if m == nil {
		return nil
	}
	return append([]string(nil), m.raw...)
}

func globToRegex(pattern string) (string, error) {
	pattern = strings.TrimPrefix(pattern, "./")
	if pattern == "" {
		return "", fmt.Errorf("empty pattern")
	}
	rooted := strings.HasPrefix(pattern, "/")
	pattern = strings.TrimPrefix(pattern, "/")
	hadSlash := strings.Contains(pattern, "/")
	if strings.HasSuffix(pattern, "/") {
		pattern += "**"
	}

	var b strings.Builder
	b.WriteString("^")
	if !rooted && !hadSlash {
		b.WriteString("(?:.*/)?")
	}
	for i := 0; i < len(pattern); i++ {
		c := pattern[i]
		switch c {
		case '*':
			j := i
			for j < len(pattern) && pattern[j] == '*' {
				j++
			}
			if j-i >= 2 {
				if j < len(pattern) && pattern[j] == '/' {
					b.WriteString("(?:[^/]+/)*")
					i = j
				} else {
					b.WriteString(".*")
					i = j - 1
				}
			} else {
				b.WriteString("[^/]*")
				i = j - 1
			}
		case '?':
			b.WriteString("[^/]")
		case '[':
			j := i + 1
			neg := false
			if j < len(pattern) && (pattern[j] == '!' || pattern[j] == '^') {
				neg = true
				j++
			}
			start := j
			for ; j < len(pattern); j++ {
				if pattern[j] == '\\' && j+1 < len(pattern) {
					j++
					continue
				}
				if pattern[j] == ']' {
					break
				}
			}
			if j >= len(pattern) {
				return "", fmt.Errorf("unterminated character class")
			}
			content := pattern[start:j]
			if content == "" {
				return "", fmt.Errorf("empty character class")
			}
			b.WriteString("[")
			if neg {
				b.WriteString("^")
			}
			for k := 0; k < len(content); k++ {
				ch := content[k]
				if ch == '\\' && k+1 < len(content) {
					k++
					b.WriteString(regexp.QuoteMeta(string(content[k])))
					continue
				}
				switch ch {
				case '-':
					b.WriteString("-")
				case ']':
					b.WriteString(`\]`)
				default:
					b.WriteString(regexp.QuoteMeta(string(ch)))
				}
			}
			b.WriteString("]")
			i = j
		case '\\':
			if i+1 >= len(pattern) {
				return "", fmt.Errorf("trailing escape")
			}
			i++
			b.WriteString(regexp.QuoteMeta(string(pattern[i])))
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	return b.String(), nil
}
