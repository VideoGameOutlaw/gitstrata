// Package gitlog parses the output of git plumbing commands: commit metadata,
// zero-context patches and raw tree differences.
package gitlog

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// CommitFormat is the NUL-delimited pretty format of the metadata pass.
const CommitFormat = "%x00%H%x00%aN%x00%aE%x00%ct%x00%P%x00%s"

// PatchFormat introduces every commit of the patch and raw passes. Patch
// content always starts with one of "+-\ ", so a line that starts with NUL is
// unambiguously a commit.
const PatchFormat = "%x00%H"

// maxDate is the last second of the year 9999. Later dates are corrupt.
const maxDate = 253402300799

const maxSubject = 400

// Commit is the metadata needed by the analyser.
type Commit struct {
	Hash    string
	Author  string
	Email   string
	Time    time.Time
	TimeOK  bool // false when the commit carries no usable committer date
	Parents []string
	Subject string
}

// ReadCommits reads a `git rev-list --format=CommitFormat` stream.
func ReadCommits(r io.Reader) ([]Commit, error) {
	br := bufio.NewReaderSize(r, 1<<16)
	var out []Commit
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 && line[0] == 0 {
			if line[len(line)-1] != '\n' {
				return nil, ErrTruncated
			}
			c, perr := parseHeader(line[:len(line)-1])
			if perr != nil {
				return nil, perr
			}
			out = append(out, c)
		}
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
	}
}

// ErrTruncated reports a stream that ended before its last record.
var ErrTruncated = errors.New("git output ended early")

func parseHeader(line []byte) (Commit, error) {
	parts := bytes.Split(line[1:], []byte{0})
	if len(parts) != 6 {
		return Commit{}, fmt.Errorf("bad commit header with %d fields", len(parts))
	}
	c := Commit{
		Hash:    string(parts[0]),
		Author:  CleanText(string(parts[1])),
		Email:   CleanText(string(parts[2])),
		Parents: strings.Fields(string(parts[4])),
		Subject: CleanText(string(parts[5])),
	}
	// Git leaves a placeholder in place when the identity line is malformed.
	if c.Author == "%aN" {
		c.Author = ""
	}
	if c.Email == "%aE" {
		c.Email = ""
	}
	if r := []rune(c.Subject); len(r) > maxSubject {
		c.Subject = string(r[:maxSubject]) + "…"
	}
	// A commit object can carry a missing or absurd date; git prints such a
	// date as an empty string or an out-of-range number.
	ct, err := strconv.ParseInt(string(parts[3]), 10, 64)
	if err == nil && ct >= -maxDate && ct <= maxDate {
		c.Time, c.TimeOK = time.Unix(ct, 0).UTC(), true
	}
	return c, nil
}

// CleanText makes repository-controlled text safe to print in a terminal and
// legal in XML: invalid UTF-8, control characters, bidirectional overrides and
// non-characters become U+FFFD.
func CleanText(s string) string {
	clean := true
	for _, r := range s {
		if badRune(r) {
			clean = false
			break
		}
	}
	if clean {
		return s
	}
	return strings.Map(func(r rune) rune {
		if badRune(r) {
			return utf8.RuneError
		}
		return r
	}, s)
}

func badRune(r rune) bool {
	switch {
	case r == utf8.RuneError, unicode.IsControl(r), r&0xfffe == 0xfffe:
		return true
	case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069, r == 0x2028, r == 0x2029:
		return true
	}
	return false
}
