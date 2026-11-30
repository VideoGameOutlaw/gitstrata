package gitlog

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/VideoGameOutlaw/gitstrata/internal/lineage"
)

func header(hash, author, email string, ct int64, parents, subject string) string {
	return "\x00" + hash + "\x00" + author + "\x00" + email + "\x00" +
		itoa(ct) + "\x00" + parents + "\x00" + subject + "\n"
}

func itoa(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var b [24]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

func TestWalkParsesFileForms(t *testing.T) {
	stream := header("aaa", "Ada Voss", "ada@example.com", 1700000000, "", "root") + `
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
	var gotCommit Commit
	var gotFiles []FileChange
	err := Walk(strings.NewReader(stream), func(c Commit, fs []FileChange) error {
		gotCommit, gotFiles = c, fs
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if gotCommit.Hash != "aaa" || gotCommit.Author != "Ada Voss" || !gotCommit.Time.Equal(time.Unix(1700000000, 0).UTC()) {
		t.Fatalf("bad commit metadata: %+v", gotCommit)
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
	if rename.OldPath != "old b.txt" || rename.NewPath != "new c.txt" || !rename.IsRename {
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
	if !gotFiles[6].Submodule || len(gotFiles[6].Edits) != 0 {
		t.Fatalf("submodule: %+v", gotFiles[6])
	}
	if !gotFiles[7].Symlink || len(gotFiles[7].Edits) != 0 {
		t.Fatalf("symlink: %+v", gotFiles[7])
	}
	if gotFiles[7].NewPath != "link" {
		t.Fatalf("symlink path: %+v", gotFiles[7])
	}
}

func TestWalkHunkContentThatLooksLikeHeader(t *testing.T) {
	stream := header("bbb", "A", "a@b", 1, "p", "subject") + `
diff --git a/f b/f
index 1..2 100644
--- a/f
+++ b/f
@@ -1 +1 @@
---old
+++new
`
	var files []FileChange
	err := Walk(strings.NewReader(stream), func(c Commit, fs []FileChange) error {
		files = fs
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].OldPath != "f" {
		t.Fatalf("files: %+v", files)
	}
	if !reflect.DeepEqual(files[0].Edits, []lineage.Edit{{OldIndex: 0, OldCount: 1, NewCount: 1}}) {
		t.Fatalf("edits: %+v", files[0].Edits)
	}
}

func TestWalkMultipleCommits(t *testing.T) {
	stream := header("aaa", "A", "a@b", 1, "", "one") + `
diff --git a/f b/f
new file mode 100644
--- /dev/null
+++ b/f
@@ -0,0 +1 @@
+hello
` + header("bbb", "B", "b@b", 2, "aaa", "two") + `
diff --git a/f b/f
index 1..2 100644
--- a/f
+++ b/f
@@ -1 +1 @@
-hello
+goodbye
`
	var hashes []string
	err := Walk(strings.NewReader(stream), func(c Commit, fs []FileChange) error {
		hashes = append(hashes, c.Hash)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(hashes, []string{"aaa", "bbb"}) {
		t.Fatalf("hashes: %v", hashes)
	}
}

func TestParsePathsWithSpaces(t *testing.T) {
	o, n := parseDiffGit("a/sp ace.txt b/sp ace.txt")
	if o != "sp ace.txt" || n != "sp ace.txt" {
		t.Fatalf("got %q %q", o, n)
	}
	o, n = parseDiffGit(`"a/od d" "b/od d"`)
	if o != "od d" || n != "od d" {
		t.Fatalf("quoted got %q %q", o, n)
	}
	o, n, ok := parseBinaryFiles("Binary files a/sp ace.txt and b/sp ace.txt differ")
	if !ok || o != "sp ace.txt" || n != "sp ace.txt" {
		t.Fatalf("binary got %q %q %v", o, n, ok)
	}
}

func TestWalkRejectsContext(t *testing.T) {
	stream := header("aaa", "A", "a@b", 1, "", "one") + `
diff --git a/f b/f
index 1..1 100644
--- a/f
+++ b/f
@@ -1 +1 @@
 context
`
	err := Walk(strings.NewReader(stream), func(Commit, []FileChange) error { return nil })
	if err == nil {
		t.Fatal("expected context error")
	}
}
