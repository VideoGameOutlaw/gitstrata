// Package gitlog reads first-parent git history without invoking blame.
package gitlog

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/VideoGameOutlaw/gitstrata/internal/lineage"
)

// CommitFormat is the NUL-delimited format used for both the metadata pass and
// the patch pass. A patch line can never contain NUL, so a line beginning with
// NUL is unambiguously a commit header.
const CommitFormat = "%x00%H%x00%aN%x00%aE%x00%ct%x00%P%x00%s"

// Commit is the metadata needed by the analyser.
type Commit struct {
	Hash    string
	Author  string
	Email   string
	Time    time.Time
	Parents []string
	Subject string
}

// IsMerge reports whether the commit has more than one parent.
func (c Commit) IsMerge() bool { return len(c.Parents) > 1 }

// FileChange is one file's portion of a commit diff.
type FileChange struct {
	OldPath   string
	NewPath   string
	Edits     []lineage.Edit
	Added     int
	Deleted   int
	Binary    bool
	Submodule bool
	Symlink   bool
	IsRename  bool
}

// Handler receives commits in first-parent order. The files slice may be empty
// for a commit that changed nothing.
type Handler func(Commit, []FileChange) error

var hunkHeader = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

type block struct {
	diffOld, diffNew     string
	oldPath, newPath     string
	hasOld, hasNew       bool
	renameFrom, renameTo string
	mode                 int
	text                 bool
	binary               bool
	submodule            bool
	symlink              bool
	edits                []lineage.Edit
	added, deleted       int
	hunkOld, hunkNew     int
	inHunk               bool
}

// Walk parses a `git log --first-parent --reverse -p -U0 -M` stream.
func Walk(r io.Reader, handler Handler) error {
	br := bufio.NewReaderSize(r, 1<<20)
	var (
		cur      *Commit
		files    []FileChange
		curBlock *block
		binary   bool
	)
	finishBlock := func() error {
		if curBlock == nil {
			return nil
		}
		if curBlock.inHunk && (curBlock.hunkOld != 0 || curBlock.hunkNew != 0) {
			return errors.New("truncated hunk at file boundary")
		}
		fc := curBlock.finish()
		if fc.OldPath != "" || fc.NewPath != "" {
			files = append(files, fc)
		}
		curBlock = nil
		return nil
	}
	finishCommit := func() error {
		if cur == nil {
			return nil
		}
		if err := finishBlock(); err != nil {
			return err
		}
		if err := handler(*cur, files); err != nil {
			return err
		}
		cur, files = nil, nil
		return nil
	}

	for {
		line, err := br.ReadString('\n')
		if len(line) > 0 {
			line = strings.TrimSuffix(line, "\n")
			line = strings.TrimSuffix(line, "\r")
			if strings.HasPrefix(line, "\x00") {
				if err := finishCommit(); err != nil {
					return err
				}
				c, perr := parseHeader(line)
				if perr != nil {
					return perr
				}
				cur = &c
				binary = false
				continue
			}
			if cur == nil {
				// Stray text before the first header (should not happen).
				if err == io.EOF {
					break
				}
				continue
			}
			if binary {
				if strings.HasPrefix(line, "diff --git ") {
					binary = false
				} else {
					continue
				}
			}
			if strings.HasPrefix(line, "diff --git ") {
				if err := finishBlock(); err != nil {
					return err
				}
				o, n := parseDiffGit(strings.TrimPrefix(line, "diff --git "))
				curBlock = &block{diffOld: o, diffNew: n}
				continue
			}
			if curBlock != nil && curBlock.inHunk {
				if handled, herr := curBlock.consumeHunkLine(line); handled {
					if herr != nil {
						return herr
					}
					continue
				}
			}
			if curBlock == nil {
				continue
			}
			switch {
			case strings.HasPrefix(line, "--- "):
				p, perr := parsePatchPath(strings.TrimPrefix(line, "--- "))
				if perr != nil {
					return perr
				}
				curBlock.oldPath, curBlock.hasOld = p, true
			case strings.HasPrefix(line, "+++ "):
				p, perr := parsePatchPath(strings.TrimPrefix(line, "+++ "))
				if perr != nil {
					return perr
				}
				curBlock.newPath, curBlock.hasNew = p, true
			case strings.HasPrefix(line, "rename from "):
				p, perr := unquotePath(strings.TrimPrefix(line, "rename from "))
				if perr != nil {
					return perr
				}
				curBlock.renameFrom, curBlock.hasOld = p, true
			case strings.HasPrefix(line, "rename to "):
				p, perr := unquotePath(strings.TrimPrefix(line, "rename to "))
				if perr != nil {
					return perr
				}
				curBlock.renameTo, curBlock.hasNew = p, true
			case strings.HasPrefix(line, "new file mode "):
				curBlock.mode = parseMode(strings.TrimPrefix(line, "new file mode "))
				curBlock.oldPath, curBlock.hasOld = "", true
			case strings.HasPrefix(line, "deleted file mode "):
				curBlock.mode = parseMode(strings.TrimPrefix(line, "deleted file mode "))
				curBlock.newPath, curBlock.hasNew = "", true
			case strings.HasPrefix(line, "old mode "):
				// Only the destination mode matters for line ownership.
			case strings.HasPrefix(line, "new mode "):
				curBlock.mode = parseMode(strings.TrimPrefix(line, "new mode "))
			case strings.HasPrefix(line, "index "):
				if m := parseIndexMode(strings.TrimPrefix(line, "index ")); m != 0 {
					curBlock.mode = m
				}
			case strings.HasPrefix(line, "@@ "):
				ed, perr := curBlock.startHunk(line)
				if perr != nil {
					return perr
				}
				_ = ed
			case strings.HasPrefix(line, "Binary files "):
				curBlock.binary = true
				o, n, ok := parseBinaryFiles(line)
				if ok {
					curBlock.oldPath, curBlock.hasOld = o, true
					curBlock.newPath, curBlock.hasNew = n, true
				}
			case line == "GIT binary patch":
				curBlock.binary = true
				binary = true
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	return finishCommit()
}

func (b *block) consumeHunkLine(line string) (bool, error) {
	if strings.HasPrefix(line, "\\") {
		return true, nil
	}
	if b.hunkOld == 0 && b.hunkNew == 0 {
		b.inHunk = false
		return false, nil
	}
	switch {
	case strings.HasPrefix(line, "+"):
		b.hunkNew--
		b.added++
		return true, nil
	case strings.HasPrefix(line, "-"):
		b.hunkOld--
		b.deleted++
		return true, nil
	case line == "":
		// A blank line with counts outstanding means the stream ended early.
		return true, nil
	case strings.HasPrefix(line, " "):
		return true, errors.New("unexpected context line: gitstrata requires -U0")
	default:
		return true, fmt.Errorf("unexpected hunk line %q", line)
	}
}

func (b *block) startHunk(line string) (lineage.Edit, error) {
	m := hunkHeader.FindStringSubmatch(line)
	if m == nil {
		return lineage.Edit{}, fmt.Errorf("bad hunk header %q", line)
	}
	oldStart := atoi(m[1])
	oldCount := 1
	if m[2] != "" {
		oldCount = atoi(m[2])
	}
	newStart := atoi(m[3])
	newCount := 1
	if m[4] != "" {
		newCount = atoi(m[4])
	}
	oldIndex := oldStart - 1
	if oldCount == 0 {
		oldIndex = oldStart
	}
	_ = newStart
	e := lineage.Edit{OldIndex: oldIndex, OldCount: oldCount, NewCount: newCount}
	b.edits = append(b.edits, e)
	b.hunkOld, b.hunkNew = oldCount, newCount
	b.inHunk = true
	b.text = true
	return e, nil
}

func (b *block) finish() FileChange {
	oldPath := b.diffOld
	newPath := b.diffNew
	if b.hasOld {
		oldPath = b.oldPath
	}
	if b.hasNew {
		newPath = b.newPath
	}
	if b.renameFrom != "" {
		oldPath = b.renameFrom
	}
	if b.renameTo != "" {
		newPath = b.renameTo
	}
	fc := FileChange{
		OldPath:  oldPath,
		NewPath:  newPath,
		Added:    b.added,
		Deleted:  b.deleted,
		Binary:   b.binary,
		IsRename: b.renameFrom != "" && b.renameTo != "",
	}
	switch b.mode & 0o170000 {
	case 0o120000:
		fc.Symlink = true
	case 0o160000:
		fc.Submodule = true
	}
	if !fc.Binary && !fc.Symlink && !fc.Submodule {
		fc.Edits = b.edits
	}
	if b.binary || fc.Symlink || fc.Submodule {
		fc.Added, fc.Deleted = 0, 0
	}
	return fc
}

// ReadCommits reads only commit metadata, without patches.
func ReadCommits(r io.Reader) ([]Commit, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	var out []Commit
	for sc.Scan() {
		line := strings.TrimSuffix(sc.Text(), "\r")
		if !strings.HasPrefix(line, "\x00") {
			continue
		}
		c, err := parseHeader(line)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func parseHeader(line string) (Commit, error) {
	parts := strings.Split(strings.TrimPrefix(line, "\x00"), "\x00")
	if len(parts) != 6 {
		return Commit{}, fmt.Errorf("bad commit header with %d fields", len(parts))
	}
	ct, err := strconv.ParseInt(parts[3], 10, 64)
	if err != nil {
		return Commit{}, fmt.Errorf("bad commit time %q: %w", parts[3], err)
	}
	var parents []string
	if parts[4] != "" {
		parents = strings.Fields(parts[4])
	}
	return Commit{
		Hash:    parts[0],
		Author:  parts[1],
		Email:   parts[2],
		Time:    time.Unix(ct, 0).UTC(),
		Parents: parents,
		Subject: parts[5],
	}, nil
}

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

func unquotePath(s string) (string, error) {
	s = strings.TrimSuffix(s, "\r")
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
		case '\\', '"':
			out = append(out, body[i])
		case 'a':
			out = append(out, '\a')
		case 'b':
			out = append(out, '\b')
		case 't':
			out = append(out, '\t')
		case 'n':
			out = append(out, '\n')
			// Git's quote.c uses \v and \f too.
		case 'v':
			out = append(out, '\v')
		case 'f':
			out = append(out, '\f')
		case 'r':
			out = append(out, '\r')
		case '0', '1', '2', '3', '4', '5', '6', '7':
			v := 0
			n := 0
			for n < 3 && i < len(body) && body[i] >= '0' && body[i] <= '7' {
				v = v*8 + int(body[i]-'0')
				i++
				n++
			}
			i--
			out = append(out, byte(v))
		default:
			out = append(out, body[i])
		}
	}
	return string(out), nil
}

func parseMode(s string) int {
	v, err := strconv.ParseInt(strings.TrimSpace(s), 8, 32)
	if err != nil {
		return 0
	}
	return int(v)
}

func parseIndexMode(s string) int {
	fields := strings.Fields(s)
	if len(fields) < 2 {
		return 0
	}
	return parseMode(fields[len(fields)-1])
}

func parseDiffGit(rest string) (string, string) {
	// Quoted paths are unambiguous and may contain spaces.
	if old, after, ok := takeGitToken(rest); ok {
		if newTok, tail, ok2 := takeGitToken(strings.TrimPrefix(after, " ")); ok2 && strings.TrimSpace(tail) == "" {
			return stripAB(old), stripAB(newTok)
		}
	}
	// Unquoted spaces make the header ambiguous. For non-rename diffs both
	// names are equal, so choose the split that agrees.
	for i := 0; i+3 <= len(rest); i++ {
		if rest[i] == ' ' && strings.HasPrefix(rest[i+1:], "b/") && strings.HasPrefix(rest, "a/") {
			left, right := rest[:i], rest[i+1:]
			if left[2:] == right[2:] {
				return left[2:], right[2:]
			}
		}
	}
	if strings.HasPrefix(rest, "a/") {
		// Last resort: assume both sides name the same path.
		return rest[2:], rest[2:]
	}
	return "", ""
}

func takeGitToken(s string) (string, string, bool) {
	if s == "" {
		return "", "", false
	}
	if s[0] != '"' {
		i := strings.IndexByte(s, ' ')
		if i < 0 {
			return s, "", true
		}
		return s[:i], s[i:], true
	}
	escaped := false
	for i := 1; i < len(s); i++ {
		if escaped {
			escaped = false
			continue
		}
		switch s[i] {
		case '\\':
			escaped = true
		case '"':
			tok, err := unquotePath(s[:i+1])
			if err != nil {
				return "", "", false
			}
			return tok, s[i+1:], true
		}
	}
	return "", "", false
}

func parseBinaryFiles(line string) (string, string, bool) {
	rest := strings.TrimPrefix(line, "Binary files ")
	rest = strings.TrimSuffix(rest, " differ")
	parts := strings.Split(rest, " and ")
	if len(parts) < 2 {
		return "", "", false
	}
	for i := 1; i < len(parts); i++ {
		left := strings.Join(parts[:i], " and ")
		right := strings.Join(parts[i:], " and ")
		o, ok1 := binarySide(left, "a/")
		n, ok2 := binarySide(right, "b/")
		if ok1 && ok2 {
			return o, n, true
		}
	}
	return "", "", false
}

func binarySide(s, prefix string) (string, bool) {
	if s == "/dev/null" {
		return "", true
	}
	p, err := unquotePath(s)
	if err != nil {
		return "", false
	}
	if !strings.HasPrefix(p, prefix) {
		return "", false
	}
	return p[2:], true
}

func atoi(s string) int {
	v, _ := strconv.Atoi(s)
	return v
}
