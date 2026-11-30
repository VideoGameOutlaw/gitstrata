package gitlog

import (
	"errors"
	"fmt"
	"strings"
)

// parsePatchPath decodes the path of a "--- " or "+++ " line. Git appends a
// tab when the path contains a space.
func parsePatchPath(s string) (string, error) {
	s = strings.TrimSuffix(s, "\t")
	if s == "/dev/null" {
		return "", nil
	}
	p, err := unquotePath(s)
	if err != nil {
		return "", err
	}
	return stripAB(p), nil
}

func stripAB(p string) string {
	if strings.HasPrefix(p, "a/") || strings.HasPrefix(p, "b/") {
		return p[2:]
	}
	return p
}

// unquotePath reverses git's C-style path quoting.
func unquotePath(s string) (string, error) {
	if !strings.HasPrefix(s, "\"") {
		return s, nil
	}
	if len(s) < 2 || !strings.HasSuffix(s, "\"") {
		return "", fmt.Errorf("unterminated quoted path %q", s)
	}
	body := s[1 : len(s)-1]
	out := make([]byte, 0, len(body))
	for i := 0; i < len(body); i++ {
		c := body[i]
		if c != '\\' {
			out = append(out, c)
			continue
		}
		i++
		if i >= len(body) {
			return "", errors.New("trailing backslash in quoted path")
		}
		switch body[i] {
		case 'a':
			out = append(out, '\a')
		case 'b':
			out = append(out, '\b')
		case 't':
			out = append(out, '\t')
		case 'n':
			out = append(out, '\n')
		case 'v':
			out = append(out, '\v')
		case 'f':
			out = append(out, '\f')
		case 'r':
			out = append(out, '\r')
		case '0', '1', '2', '3', '4', '5', '6', '7':
			v, n := 0, 0
			for n < 3 && i < len(body) && body[i] >= '0' && body[i] <= '7' {
				v = v*8 + int(body[i]-'0')
				i++
				n++
			}
			i--
			out = append(out, byte(v))
		default: // backslash, double quote
			out = append(out, body[i])
		}
	}
	return string(out), nil
}

// parseDiffGit splits the "a/X b/X" part of a "diff --git" line. The result is
// used only when no "---", "+++" or rename line follows, which means that both
// sides name the same path, so the two halves have equal length.
func parseDiffGit(rest string) string {
	half := len(rest) / 2
	if len(rest)%2 == 0 || rest[half] != ' ' {
		return "" // a rename; its own lines carry the paths
	}
	left, lerr := unquotePath(rest[:half])
	right, rerr := unquotePath(rest[half+1:])
	if lerr != nil || rerr != nil || !strings.HasPrefix(left, "a/") || !strings.HasPrefix(right, "b/") || left[2:] != right[2:] {
		return ""
	}
	return left[2:]
}
