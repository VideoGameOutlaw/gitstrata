package gitlog

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/VideoGameOutlaw/gitstrata/internal/lineage"
)

// FileChange is one file's portion of a commit diff.
type FileChange struct {
	OldPath string // empty for a creation
	NewPath string // empty for a deletion
	OldOID  string // set when the patch carried a full index line
	NewOID  string
	Edits   []lineage.Edit
	Added   int
	Deleted int
	Binary  bool
	Special bool // symlink or submodule
}

// Handler receives the file changes of one commit, in stream order. Commits
// without changes may be absent from the stream.
type Handler func(hash string, files []FileChange) error

type block struct {
	path                 string // from the diff --git line
	oldPath, newPath     string
	hasOld, hasNew       bool
	renameFrom, renameTo string
	created, deleted     bool
	mode                 int
	fc                   FileChange
}

func (b *block) finish() (FileChange, error) {
	fc := b.fc
	fc.OldPath, fc.NewPath = b.path, b.path
	if b.hasOld {
		fc.OldPath = b.oldPath
	}
	if b.hasNew {
		fc.NewPath = b.newPath
	}
	if b.renameFrom != "" || b.renameTo != "" {
		fc.OldPath, fc.NewPath = b.renameFrom, b.renameTo
	}
	if b.created {
		fc.OldPath = ""
	}
	if b.deleted {
		fc.NewPath = ""
	}
	if fc.OldPath == "" && fc.NewPath == "" {
		return fc, errors.New("patch without a file name")
	}
	switch b.mode & 0o170000 {
	case 0o120000, 0o160000:
		fc.Special = true
	}
	if fc.Binary || fc.Special {
		fc.Edits, fc.Added, fc.Deleted = nil, 0, 0
	}
	return fc, nil
}

// ReadPatches parses the output of `git diff-tree --stdin -p -U0 --full-index
// --format=PatchFormat` up to the line sentinel, or to EOF when sentinel is
// empty. Line content is skipped in place and never stored.
func ReadPatches(br *bufio.Reader, sentinel string, handler Handler) error {
	var (
		hash  string
		open  bool
		files []FileChange
		cur   *block
		long  []byte
	)
	finishBlock := func() error {
		if cur == nil {
			return nil
		}
		fc, err := cur.finish()
		if err != nil {
			return err
		}
		files = append(files, fc)
		cur = nil
		return nil
	}
	finishCommit := func() error {
		if err := finishBlock(); err != nil {
			return err
		}
		if open {
			if err := handler(hash, files); err != nil {
				return err
			}
		}
		open, files = false, nil
		return nil
	}
	for {
		line, err := readLine(br, &long)
		if err == io.EOF {
			if sentinel != "" || len(line) > 0 {
				return ErrTruncated
			}
			return finishCommit()
		}
		if err != nil {
			return err
		}
		if len(line) == 0 {
			continue
		}
		if line[0] == 0 {
			if err := finishCommit(); err != nil {
				return err
			}
			hash, open = string(line[1:]), true
			continue
		}
		if sentinel != "" && string(line) == sentinel {
			return finishCommit()
		}
		if !open {
			return fmt.Errorf("unexpected diff output %q", clip(line))
		}
		if rest, ok := bytes.CutPrefix(line, []byte("diff --git ")); ok {
			if err := finishBlock(); err != nil {
				return err
			}
			cur = &block{path: parseDiffGit(string(rest))}
			continue
		}
		if cur == nil {
			return fmt.Errorf("unexpected diff output %q", clip(line))
		}
		if bytes.HasPrefix(line, []byte("@@ -")) {
			if err := cur.readHunk(br, line); err != nil {
				return err
			}
			continue
		}
		if err := cur.header(string(line)); err != nil {
			return err
		}
	}
}

func (b *block) header(line string) (err error) {
	cut := func(prefix string) (string, bool) { return strings.CutPrefix(line, prefix) }
	if s, ok := cut("--- "); ok {
		b.oldPath, err = parsePatchPath(s)
		b.hasOld = true
	} else if s, ok := cut("+++ "); ok {
		b.newPath, err = parsePatchPath(s)
		b.hasNew = true
	} else if s, ok := cut("rename from "); ok {
		b.renameFrom, err = unquotePath(s)
	} else if s, ok := cut("rename to "); ok {
		b.renameTo, err = unquotePath(s)
	} else if s, ok := cut("new file mode "); ok {
		b.created, b.mode = true, parseMode(s)
	} else if s, ok := cut("deleted file mode "); ok {
		b.deleted, b.mode = true, parseMode(s)
	} else if s, ok := cut("new mode "); ok {
		b.mode = parseMode(s)
	} else if s, ok := cut("index "); ok {
		oids, mode, _ := strings.Cut(s, " ")
		if mode != "" {
			b.mode = parseMode(mode)
		}
		b.fc.OldOID, b.fc.NewOID, _ = strings.Cut(oids, "..")
	} else if strings.HasPrefix(line, "Binary files ") {
		b.fc.Binary = true
	}
	return err
}

// readHunk parses a hunk header and consumes the hunk's content lines.
func (b *block) readHunk(br *bufio.Reader, line []byte) error {
	e, err := parseHunk(line)
	if err != nil {
		return err
	}
	b.fc.Edits = append(b.fc.Edits, e)
	b.fc.Added += e.NewCount
	b.fc.Deleted += e.OldCount
	oldLeft, newLeft := e.OldCount, e.NewCount
	for oldLeft > 0 || newLeft > 0 {
		first, err := skipLine(br)
		if err == io.EOF {
			return ErrTruncated
		}
		if err != nil {
			return err
		}
		switch first {
		case '+':
			newLeft--
		case '-':
			oldLeft--
		case '\\': // "\ No newline at end of file"
		default:
			return fmt.Errorf("unexpected hunk line starting with %q", first)
		}
		if oldLeft < 0 || newLeft < 0 {
			return errors.New("hunk is longer than its header says")
		}
	}
	return nil
}

// parseHunk parses "@@ -a[,b] +c[,d] @@".
func parseHunk(line []byte) (lineage.Edit, error) {
	bad := func() (lineage.Edit, error) {
		return lineage.Edit{}, fmt.Errorf("bad hunk header %q", clip(line))
	}
	s := line[len("@@ -"):]
	oldStart, s, ok := takeInt(s)
	if !ok {
		return bad()
	}
	oldCount, newCount := 1, 1
	if len(s) > 0 && s[0] == ',' {
		if oldCount, s, ok = takeInt(s[1:]); !ok {
			return bad()
		}
	}
	if s, ok = bytes.CutPrefix(s, []byte(" +")); !ok {
		return bad()
	}
	if _, s, ok = takeInt(s); !ok {
		return bad()
	}
	if len(s) > 0 && s[0] == ',' {
		if newCount, s, ok = takeInt(s[1:]); !ok {
			return bad()
		}
	}
	if !bytes.HasPrefix(s, []byte(" @@")) {
		return bad()
	}
	// A pure insertion names the line it follows.
	index := oldStart
	if oldCount > 0 {
		index--
	}
	if index < 0 {
		return bad()
	}
	return lineage.Edit{OldIndex: index, OldCount: oldCount, NewCount: newCount}, nil
}

func takeInt(s []byte) (int, []byte, bool) {
	n, i := 0, 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' && i < 18 {
		n = n*10 + int(s[i]-'0')
		i++
	}
	return n, s[i:], i > 0
}

// RawChange is one line of `git diff-tree --raw --no-abbrev`.
type RawChange struct {
	Status           byte
	OldMode, NewMode int
	OldOID, NewOID   string
	Path             string
}

// Regular reports whether a tree entry mode is an ordinary file.
func Regular(mode int) bool { return mode&0o170000 == 0o100000 }

// ReadRaw parses `git diff-tree --stdin --raw --no-abbrev --no-renames
// --format=PatchFormat` up to the line sentinel.
func ReadRaw(br *bufio.Reader, sentinel string, handler func(hash string, c RawChange) error) error {
	var (
		hash string
		long []byte
	)
	for {
		line, err := readLine(br, &long)
		if err == io.EOF {
			if sentinel != "" || len(line) > 0 {
				return ErrTruncated
			}
			return nil
		}
		if err != nil {
			return err
		}
		switch {
		case len(line) == 0:
		case line[0] == 0:
			hash = string(line[1:])
		case line[0] == ':':
			meta, path, ok := strings.Cut(string(line[1:]), "\t")
			f := strings.Fields(meta)
			if !ok || len(f) != 5 || hash == "" {
				return fmt.Errorf("bad raw line %q", clip(line))
			}
			p, err := unquotePath(path)
			if err != nil {
				return err
			}
			c := RawChange{Status: f[4][0], OldMode: parseMode(f[0]), NewMode: parseMode(f[1]), OldOID: f[2], NewOID: f[3], Path: p}
			if err := handler(hash, c); err != nil {
				return err
			}
		case string(line) == sentinel:
			return nil
		default:
			return fmt.Errorf("unexpected raw output %q", clip(line))
		}
	}
}

// readLine returns the next line without its newline. The slice is valid until
// the next read. A final line without a newline is returned with io.EOF.
func readLine(br *bufio.Reader, long *[]byte) ([]byte, error) {
	line, err := br.ReadSlice('\n')
	if err == nil {
		return line[:len(line)-1], nil
	}
	if err != bufio.ErrBufferFull {
		return line, err
	}
	*long = append((*long)[:0], line...)
	for err == bufio.ErrBufferFull {
		line, err = br.ReadSlice('\n')
		*long = append(*long, line...)
	}
	if err != nil {
		return *long, err
	}
	return (*long)[:len(*long)-1], nil
}

// skipLine discards one line of any length and returns its first byte.
func skipLine(br *bufio.Reader) (byte, error) {
	line, err := br.ReadSlice('\n')
	if len(line) == 0 {
		return 0, err
	}
	first := line[0]
	for err == bufio.ErrBufferFull {
		_, err = br.ReadSlice('\n')
	}
	return first, err
}

func clip(line []byte) string {
	if len(line) > 80 {
		line = line[:80]
	}
	return string(line)
}

func parseMode(s string) int {
	v, err := strconv.ParseInt(strings.TrimSpace(s), 8, 32)
	if err != nil {
		return 0
	}
	return int(v)
}
