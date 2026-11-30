package analyze

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func lines(prefix string, n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "%s %d\n", prefix, i)
	}
	return b.String()
}

func TestLineEndings(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	long := strings.Repeat("z", 3<<20)
	f.chain(
		tree{"bare": text("one\ntwo"), "crlf": text("a\r\nb\r\n"), "cr": text("a\rb\rc"), "only": text("\n\n"), "empty": text(""), "huge": text(long + "\nx\n"), "dash": text("-- a\n++ b\n\\ c\n@@ -1 +1 @@\n")},
		tree{"bare": text("one\ntwo\n"), "crlf": text("a\nb\r\n"), "cr": text("a\rb\rc\n"), "only": text("\n\n\n"), "empty": text("x"), "huge": text("y" + long + "\nx\n"), "dash": text("-- a\n--- b\n+++ c\n\\ c\n@@ -1 +1 @@\n")},
	)
	dir := f.finish()
	res := mustRun(t, dir, Options{})
	wantOwners(t, res, "bare", 1, 2)
	wantOwners(t, res, "crlf", 2, 1)
	wantOwners(t, res, "cr", 2)
	wantOwners(t, res, "only", 1, 1, 2)
	wantOwners(t, res, "empty", 2)
	wantOwners(t, res, "huge", 2, 1)
	wantOwners(t, res, "dash", 1, 2, 2, 1, 1)
	matchBlame(t, dir, res)
}

// A file that turns from binary to text used to vanish from the model for good.
func TestBinaryTransitions(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	late := strings.Repeat("a\n", 8000) // NUL after git's 8000-byte probe
	f.chain(
		tree{"a": text("\x00bin\n"), "b": text("one\ntwo\n"), "late": text(late + "\x00\n"), "c": text("\x00\x01")},
		tree{"a": text("one\ntwo\nthree"), "b": text("\x00\n"), "late": text(late + "\x00\nend\n"), "c": text("\x00\x02")},
		tree{"a": text("one\nTWO\nthree\n"), "b": text("one\ntwo\n"), "late": text(late + "\x00\nend\n"), "moved/c": text("\x00\x02")},
		tree{"moved/a": text("one\nTWO\nthree\nfour\n"), "b": text("one\ntwo\n"), "late": text(late + "\x00\nend\n"), "moved/c": text("now text\n")},
	)
	res := mustRun(t, f.finish(), Options{})
	wantOwners(t, res, "moved/a", 2, 3, 3, 4)
	wantOwners(t, res, "b", 3, 3)
	wantOwners(t, res, "moved/c", 4)
	if got := owners(t, res, "late"); len(got) != 8002 || got[8000] != 1 || got[8001] != 2 {
		t.Errorf("late NUL: %d lines", len(got))
	}
}

// Attributes must not decide what counts as text, and a bare clone must agree
// with a checkout.
func TestAttributesAreIgnored(t *testing.T) {
	t.Parallel()
	attrs := text("*.lock -diff\n*.dat diff\n*.js diff=broken\n*.bin binary\n* text=auto eol=crlf working-tree-encoding=UTF-16\n")
	f := newFixture(t)
	f.chain(
		tree{".gitattributes": attrs, "x.lock": text("a\nb\nc\n"), "y.dat": text("\x00\n"), "z.js": text("1\n2\n"), "w.bin": text("p\nq\n")},
		tree{".gitattributes": attrs, "x.lock": text("a\nB\nc\n"), "y.dat": text("\x00\x01\n"), "z.js": text("1\n2\n3\n"), "w.bin": text("p\nq\nr\n")},
	)
	bare := f.finish()
	want := mustRun(t, bare, Options{})
	wantOwners(t, want, "x.lock", 1, 2, 1)
	wantOwners(t, want, "z.js", 1, 1, 2)
	wantOwners(t, want, "w.bin", 1, 1, 2)
	wantOwners(t, want, "y.dat")

	work := filepath.Join(t.TempDir(), "work")
	runGit(t, nil, "clone", "-q", bare, work)
	if got := mustRun(t, work, Options{}); describe(got) != describe(want) {
		t.Errorf("checkout differs from bare clone:\n%s\n%s", describe(got), describe(want))
	}

	// $GIT_DIR/info/attributes cannot be switched off; the fallback must agree.
	info := filepath.Join(bare, "info")
	if err := os.MkdirAll(info, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(info, "attributes"), []byte("* -diff\n*.dat diff\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := mustRun(t, bare, Options{}); describe(got) != describe(want) {
		t.Errorf("info/attributes changed the result:\n%s\n%s", describe(got), describe(want))
	}
}

func TestTypeAndModeChanges(t *testing.T) {
	t.Parallel()
	sub := strings.Repeat("a", 40)
	sub2 := strings.Repeat("b", 40)
	f := newFixture(t)
	f.chain(
		tree{"run": text("1\n2\n"), "l": text("one\ntwo\n"), "s": entry{"120000", "target"}, "m": entry{"160000", sub}, "d": text("file\n"), "e/x": text("deep\nfile\n"), "v": text("x\n")},
		tree{"run": entry{"100755", "1\n2\n"}, "l": entry{"120000", "run"}, "s": entry{"120000", "other"}, "m": entry{"160000", sub2}, "d/inner": text("inner\n"), "e": text("flat\n"), "v": entry{"160000", sub}},
		tree{"run": entry{"100755", "1\n2\n3\n"}, "l": text("one\ntwo\n"), "s": text("now a file\n"), "m": text("vendored\n"), "d/inner": text("inner\nmore\n"), "e": text("flat\n"), "v": text("x\n")},
	)
	dir := f.finish()
	res := mustRun(t, dir, Options{})
	wantOwners(t, res, "run", 1, 1, 3)
	wantOwners(t, res, "l", 3, 3)
	wantOwners(t, res, "s", 3)
	wantOwners(t, res, "m", 3)
	wantOwners(t, res, "d/inner", 2, 3)
	wantOwners(t, res, "e", 2)
	wantOwners(t, res, "v", 3)
	matchBlame(t, dir, res)
}

func TestHostilePaths(t *testing.T) {
	t.Parallel()
	names := []string{
		"caf\xc3\xa9", "\xff\xfe invalid", "new\nline", "tab\there", "quote\"d", "back\\slash", "x b/x",
		"x and b/y", "trailing ", " lead", "-dash", "cr\r", "esc\x1b[31m", "a/b/c", "rename from x", "\xe2\x80\xaertl",
	}
	first, second, third := tree{}, tree{}, tree{}
	for i, n := range names {
		body := lines(fmt.Sprint("file", i), 6)
		first[n] = text(body)
		first["bin/"+n] = text("\x00")
		second[n] = text(body + "more\n")
		second["bin/"+n] = text("\x00\x01")
		third["moved/"+n] = entry{"100755", body + "more\nlast\n"}
		third["bin/"+n] = text("text\n")
	}
	f := newFixture(t)
	f.chain(first, second, third)
	res := mustRun(t, f.finish(), Options{By: "dir"})
	for _, n := range names {
		wantOwners(t, res, "moved/"+n, 1, 1, 1, 1, 1, 1, 2, 3)
		wantOwners(t, res, "bin/"+n, 3)
	}
	if got, want := len(res.TrackedFiles()), 2*len(names); got != want {
		t.Errorf("%d files tracked, want %d", got, want)
	}
	for _, l := range res.Layers {
		if strings.ContainsAny(l.Label, "\x1b\n\r") {
			t.Errorf("layer label %q is not printable", l.Label)
		}
	}
}

func TestExcludeBoundary(t *testing.T) {
	t.Parallel()
	body := lines("v", 5)
	f := newFixture(t)
	f.chain(
		tree{"vendor/a.c": text(body), "b.c": text(lines("b", 4))},
		tree{"vendor/a.c": text(body + "edited\n"), "b.c": text(lines("b", 4))},
		tree{"src/a.c": text(body + "edited\nmore\n"), "vendor/b.c": text(lines("b", 4))},
		tree{"src/a.c": text(body + "edited\nmore\nlast\n"), "vendor/b.c": text(lines("b", 4))},
	)
	res := mustRun(t, f.finish(), Options{Exclude: []string{"vendor/**"}})
	wantOwners(t, res, "src/a.c", 1, 1, 1, 1, 1, 2, 3, 4)
	if _, ok := res.FileLineOwners("vendor/b.c"); ok {
		t.Error("excluded file is counted")
	}
	var got []string
	for _, c := range res.Commits {
		got = append(got, fmt.Sprintf("+%d-%d=%d", c.Added, c.Deleted, c.After))
	}
	if want := "[+4-0=4 +0-0=4 +7-4=7 +1-0=8]"; fmt.Sprint(got) != want {
		t.Errorf("got %v want %v", got, want)
	}
}
