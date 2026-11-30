package gitlog

import (
	"bufio"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/VideoGameOutlaw/gitstrata/internal/lineage"
)

func readAll(stream string, h Handler) error {
	return ReadPatches(bufio.NewReader(strings.NewReader(stream)), "", h)
}

func TestReadPatchesFileForms(t *testing.T) {
	stream := "\x00aaa\n" + `
diff --git a/a.txt b/a.txt
new file mode 100644
index 0000000..1111111
--- /dev/null
+++ b/a.txt
@@ -0,0 +1,3 @@
+one
+two
+three
diff --git a/old b.txt b/new c.txt
similarity index 60%
rename from old b.txt
rename to new c.txt
index 1111111..2222222 100644
--- a/old b.txt	
+++ b/new c.txt	
@@ -2 +2 @@
-two
+TWO
@@ -3,0 +4 @@ three
+four
diff --git "a/odd \"name\".txt" "b/odd \"name\".txt"
new file mode 100644
index 0000000..3333333
--- /dev/null
+++ "b/odd \"name\".txt"	
@@ -0,0 +1 @@
+x
diff --git "a/caf\303\251.txt" "b/caf\303\251.txt"
new file mode 100644
index 0000000..4444444
--- /dev/null
+++ "b/caf\303\251.txt"	
@@ -0,0 +1 @@
+accent
diff --git a/del.txt b/del.txt
deleted file mode 100644
index 5555555..0000000
--- a/del.txt
+++ /dev/null
@@ -1,2 +0,0 @@
-x
-y
diff --git a/bin.dat b/bin.dat
new file mode 100644
index 0000000..6666666
Binary files /dev/null and b/bin.dat differ
diff --git a/sub b/sub
index 7777777..8888888 160000
--- a/sub
+++ b/sub
@@ -1 +1 @@
-Subproject commit 1111111111111111111111111111111111111111
+Subproject commit 2222222222222222222222222222222222222222
diff --git a/link b/link
new file mode 120000
index 0000000..9999999
--- /dev/null
+++ b/link
@@ -0,0 +1 @@
+target
diff --git a/mode.txt b/mode.txt
old mode 100644
new mode 100755
`
	var gotHash string
	var gotFiles []FileChange
	err := readAll(stream, func(h string, fs []FileChange) error {
		gotHash, gotFiles = h, fs
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if gotHash != "aaa" {
		t.Fatalf("hash %q", gotHash)
	}
	if len(gotFiles) != 9 {
		t.Fatalf("got %d files: %+v", len(gotFiles), gotFiles)
	}

	creation := gotFiles[0]
	if creation.NewPath != "a.txt" || creation.OldPath != "" || creation.Added != 3 {
		t.Fatalf("creation: %+v", creation)
	}
	if !reflect.DeepEqual(creation.Edits, []lineage.Edit{{OldIndex: 0, OldCount: 0, NewCount: 3}}) {
		t.Fatalf("creation edits: %+v", creation.Edits)
	}

	rename := gotFiles[1]
	if rename.OldPath != "old b.txt" || rename.NewPath != "new c.txt" {
		t.Fatalf("rename: %+v", rename)
	}
	wantEdits := []lineage.Edit{{OldIndex: 1, OldCount: 1, NewCount: 1}, {OldIndex: 3, OldCount: 0, NewCount: 1}}
	if !reflect.DeepEqual(rename.Edits, wantEdits) {
		t.Fatalf("rename edits: %+v want %+v", rename.Edits, wantEdits)
	}

	if gotFiles[2].NewPath != `odd "name".txt` {
		t.Fatalf("quoted path: %q", gotFiles[2].NewPath)
	}
	if gotFiles[3].NewPath != "café.txt" {
		t.Fatalf("octal quoted path: %q", gotFiles[3].NewPath)
	}
	deletion := gotFiles[4]
	if deletion.OldPath != "del.txt" || deletion.NewPath != "" || deletion.Deleted != 2 {
		t.Fatalf("deletion: %+v", deletion)
	}
	if !gotFiles[5].Binary || gotFiles[5].NewPath != "bin.dat" {
		t.Fatalf("binary: %+v", gotFiles[5])
	}
	if !gotFiles[6].Special || len(gotFiles[6].Edits) != 0 {
		t.Fatalf("submodule: %+v", gotFiles[6])
	}
	if !gotFiles[7].Special || len(gotFiles[7].Edits) != 0 {
		t.Fatalf("symlink: %+v", gotFiles[7])
	}
	if gotFiles[7].NewPath != "link" {
		t.Fatalf("symlink path: %+v", gotFiles[7])
	}
	mode := gotFiles[8]
	if mode.OldPath != "mode.txt" || mode.NewPath != "mode.txt" || len(mode.Edits) != 0 || mode.Special || mode.Binary {
		t.Fatalf("mode change: %+v", mode)
	}
}

func TestHunkContentThatLooksLikeHeaders(t *testing.T) {
	stream := "\x00bbb\n" + `
diff --git a/f b/f
index 1..2 100644
--- a/f
+++ b/f
@@ -1,3 +1,4 @@
---- a/x
--- old
-@@ -1 +1 @@
+++ b/x
+diff --git a/z b/z
+@@ -9 +9 @@
+END
\\ No newline at end of file
`
	var files []FileChange
	if err := readAll(strings.ReplaceAll(stream, `\\`, `\`), func(_ string, fs []FileChange) error { files = fs; return nil }); err != nil {
		t.Fatal(err)
	}
	want := []lineage.Edit{{OldIndex: 0, OldCount: 3, NewCount: 4}}
	if len(files) != 1 || files[0].OldPath != "f" || !reflect.DeepEqual(files[0].Edits, want) {
		t.Fatalf("files: %+v", files)
	}
}

func TestSentinelEndsChunk(t *testing.T) {
	stream := "\x00aaa\n\ndiff --git a/f b/f\nindex 1..2 100644\n--- a/f\n+++ b/f\n@@ -1 +1 @@\n-END\n+END\nEND\n\x00bbb\n\nEND\n"
	br := bufio.NewReader(strings.NewReader(stream))
	for _, want := range []string{"aaa", "bbb"} {
		var got []string
		if err := ReadPatches(br, "END", func(h string, _ []FileChange) error { got = append(got, h); return nil }); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, []string{want}) {
			t.Fatalf("got %v want %s", got, want)
		}
	}
	if err := ReadPatches(br, "END", func(string, []FileChange) error { return nil }); !errors.Is(err, ErrTruncated) {
		t.Fatalf("missing sentinel: %v", err)
	}
}

func TestTruncatedStreams(t *testing.T) {
	whole := "\x00aaa\n\ndiff --git a/f b/f\nindex 1..2 100644\n--- a/f\n+++ b/f\n@@ -1,2 +1 @@\n-one\n-two\n+x\nEND\n"
	for cut := 0; cut < len(whole); cut++ {
		err := ReadPatches(bufio.NewReader(strings.NewReader(whole[:cut])), "END", func(string, []FileChange) error { return nil })
		if !errors.Is(err, ErrTruncated) {
			t.Fatalf("cut at %d: got %v, want truncation", cut, err)
		}
	}
}

func TestHugeLines(t *testing.T) {
	long := strings.Repeat("x", 1<<20)
	name := strings.Repeat("d/", 2000) + "f"
	stream := "\x00aaa\n\ndiff --git a/" + name + " b/" + name + "\nindex 1..2 100644\n--- a/" + name + "\n+++ b/" + name +
		"\n@@ -1 +1 @@ " + long + "\n-" + long + "\n+" + long + "\n"
	br := bufio.NewReaderSize(strings.NewReader(stream), 4096)
	var files []FileChange
	if err := ReadPatches(br, "", func(_ string, fs []FileChange) error { files = fs; return nil }); err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].NewPath != name || files[0].Added != 1 || files[0].Deleted != 1 {
		t.Fatalf("got %d files", len(files))
	}
}

// The path of a block without ---/+++ lines comes from the "diff --git" line,
// which git does not quote when a name merely contains spaces.
func TestHeaderOnlyPaths(t *testing.T) {
	for _, name := range []string{"sp ace.txt", "x b/x", "x and b/y", "a b/a b/a", " ", "trailing ", "b"} {
		for _, body := range []string{
			"old mode 100644\nnew mode 100755\n",
			"index 1..2 100644\nBinary files a/" + name + " and b/" + name + " differ\n",
			"new file mode 100644\nindex 0..1\n",
		} {
			stream := "\x00aaa\n\ndiff --git a/" + name + " b/" + name + "\n" + body
			var files []FileChange
			if err := readAll(stream, func(_ string, fs []FileChange) error { files = fs; return nil }); err != nil {
				t.Fatal(err)
			}
			if len(files) != 1 || files[0].NewPath != name {
				t.Fatalf("%q: got %+v", name, files)
			}
		}
	}
	if got := parseDiffGit(`"a/od\td" "b/od\td"`); got != "od\td" {
		t.Fatalf("quoted got %q", got)
	}
}

func TestRejectsContext(t *testing.T) {
	stream := "\x00aaa\n\ndiff --git a/f b/f\nindex 1..1 100644\n--- a/f\n+++ b/f\n@@ -1 +1 @@\n context\n"
	if err := readAll(stream, func(string, []FileChange) error { return nil }); err == nil {
		t.Fatal("expected context error")
	}
}

func TestReadRaw(t *testing.T) {
	stream := "\x00aaa\n\n:000000 100644 000 abc A\tplain name\n:120000 000000 def 000 D\t\"tab\\there\"\nEND\n"
	var got []string
	err := ReadRaw(bufio.NewReader(strings.NewReader(stream)), "END", func(h string, c RawChange) error {
		got = append(got, fmt.Sprintf("%s %c %o %o %s %q", h, c.Status, c.OldMode, c.NewMode, c.NewOID, c.Path))
		return nil
	})
	want := []string{`aaa A 0 100644 abc "plain name"`, `aaa D 120000 0 000 "tab\there"`}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%v %q", err, got)
	}
}

func TestReadCommits(t *testing.T) {
	head := func(date, subject string) string {
		return "commit aaa\n\x00aaa\x00Ada Voss\x00ada@example.com\x00" + date + "\x00p1 p2\x00" + subject + "\n"
	}
	got, err := ReadCommits(strings.NewReader(head("1700000000", "root") + head("", "no date") + head("99999999999999999", "far") + head("5", "bad\x1b[31m\xff\u202e") + head("6", strings.Repeat("y", 1<<20))))
	if err != nil || len(got) != 5 {
		t.Fatalf("%v %d", err, len(got))
	}
	if c := got[0]; c.Author != "Ada Voss" || !c.Time.Equal(time.Unix(1700000000, 0)) || !c.TimeOK || len(c.Parents) != 2 || c.Subject != "root" {
		t.Fatalf("%+v", c)
	}
	if got[1].TimeOK || got[2].TimeOK {
		t.Fatal("unusable dates must be marked")
	}
	if want := "bad\ufffd[31m\ufffd\ufffd"; got[3].Subject != want {
		t.Fatalf("subject %q want %q", got[3].Subject, want)
	}
	if len(got[4].Subject) > 500 {
		t.Fatal("subject not shortened")
	}
	if _, err := ReadCommits(strings.NewReader("\x00aaa\x00Ada")); !errors.Is(err, ErrTruncated) {
		t.Fatalf("truncated header: %v", err)
	}
}
