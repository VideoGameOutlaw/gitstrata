package analyze

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// fixture builds a bare repository through one `git fast-import`, which can
// also write trees that no file system could hold.
type fixture struct {
	t       *testing.T
	dir     string
	stream  bytes.Buffer
	mark    int
	tags    []string
	objects string
}

type entry struct {
	mode string // defaults to 100644
	data string // file content, link target, or commit id for mode 160000
}

type tree map[string]entry

func text(s string) entry { return entry{data: s} }

func (tr tree) clone() tree {
	out := make(tree, len(tr))
	for k, v := range tr {
		out[k] = v
	}
	return out
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	return &fixture{t: t, dir: filepath.Join(t.TempDir(), "fix.git"), objects: "sha1"}
}

const fixtureEpoch = 1577865600 // 2020-01-01 08:00 UTC

// commit records the whole tree on branch and returns the commit's mark. The
// first parent, if any, is followed by merged parents.
func (f *fixture) commit(branch, date string, tr tree, parents ...int) int {
	f.mark++
	if date == "" {
		date = fmt.Sprintf("%d +0000", fixtureEpoch+f.mark*86400)
	}
	author := []string{"Ada Voss <ada@example.com>", "Emil Kryger <emil@example.com>"}[f.mark%2]
	w := &f.stream
	if len(parents) == 0 {
		fmt.Fprintf(w, "reset refs/heads/%s\n\n", branch) // start a new root
	}
	fmt.Fprintf(w, "commit refs/heads/%s\nmark :%d\nauthor %s %s\ncommitter %s %s\n", branch, f.mark, author, date, author, date)
	msg := fmt.Sprintf("commit %d", f.mark)
	fmt.Fprintf(w, "data %d\n%s\n", len(msg), msg)
	for i, p := range parents {
		fmt.Fprintf(w, "%s :%d\n", map[bool]string{true: "from", false: "merge"}[i == 0], p)
	}
	fmt.Fprintf(w, "deleteall\n")
	names := make([]string, 0, len(tr))
	for p := range tr {
		names = append(names, p)
	}
	sort.Strings(names)
	for _, p := range names {
		e := tr[p]
		if e.mode == "" {
			e.mode = "100644"
		}
		if e.mode == "160000" {
			fmt.Fprintf(w, "M 160000 %s %s\n", e.data, quoteForImport(p))
			continue
		}
		fmt.Fprintf(w, "M %s inline %s\ndata %d\n%s\n", e.mode, quoteForImport(p), len(e.data), e.data)
	}
	w.WriteByte('\n')
	return f.mark
}

// chain records consecutive commits on main.
func (f *fixture) chain(trees ...tree) int {
	last := 0
	for _, tr := range trees {
		if last == 0 {
			last = f.commit("main", "", tr)
		} else {
			last = f.commit("main", "", tr, last)
		}
	}
	return last
}

func quoteForImport(p string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(p); i++ {
		switch c := p[i]; {
		case c == '"' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c < 0x20 || c >= 0x7f:
			fmt.Fprintf(&b, "\\%03o", c)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func (f *fixture) finish() string {
	f.t.Helper()
	f.run("", nil, "init", "-q", "--bare", "-b", "main", "--object-format="+f.objects, f.dir)
	f.run("", f.stream.Bytes(), "-C", f.dir, "fast-import", "--quiet", "--force", "--date-format=raw-permissive")
	return f.dir
}

func (f *fixture) run(stdout string, stdin []byte, args ...string) string {
	f.t.Helper()
	return runGit(f.t, stdin, args...)
}

func runGit(t *testing.T, stdin []byte, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Env = append(gitEnv(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@example.com", "GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_ALLOW_PROTOCOL=file")
	cmd.Stdin = bytes.NewReader(stdin)
	var out, errBuf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errBuf
	if err := cmd.Run(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, errBuf.String())
	}
	return out.String()
}

func mustRun(t *testing.T, dir string, opts Options) *Result {
	t.Helper()
	res, err := Run(dir, opts)
	if err != nil {
		t.Fatal(err)
	}
	checkInvariants(t, res)
	return res
}

func checkInvariants(t *testing.T, res *Result) {
	t.Helper()
	last := 0
	res.EachCounts(func(i int, counts []int32) {
		sum := 0
		for _, v := range counts {
			if v < 0 {
				t.Fatalf("snapshot %d has a negative count", i)
			}
			sum += int(v)
		}
		if sum != res.Snapshots[i].Total {
			t.Fatalf("snapshot %d: counts sum %d total %d", i, sum, res.Snapshots[i].Total)
		}
		last = sum
	})
	files := 0
	for _, p := range res.TrackedFiles() {
		owners, _ := res.FileLineOwners(p)
		files += len(owners)
	}
	if last != res.Stats.TotalSurviving || files != last {
		t.Fatalf("final snapshot %d, statistics %d, files %d", last, res.Stats.TotalSurviving, files)
	}
}

// describe lists everything that must not depend on the environment.
func describe(res *Result) string {
	var b strings.Builder
	for _, c := range res.Commits {
		fmt.Fprintf(&b, "%s %s +%d -%d %s\n", c.Hash, c.Time.Format("2006-01-02"), c.Added, c.Deleted, c.Subject)
	}
	res.EachCounts(func(i int, counts []int32) { fmt.Fprintln(&b, i, counts) })
	paths := res.TrackedFiles()
	sort.Strings(paths)
	for _, p := range paths {
		owners, _ := res.FileLineOwners(p)
		fmt.Fprintf(&b, "%q %v\n", p, owners)
	}
	return b.String()
}

// owners returns the surviving lines of a file as commit numbers.
func owners(t *testing.T, res *Result, path string) []int {
	t.Helper()
	index := make(map[string]int)
	for i, c := range res.Commits {
		index[c.Hash] = i + 1
	}
	hashes, ok := res.FileLineOwners(path)
	if !ok {
		return nil
	}
	out := []int{}
	for _, h := range hashes {
		out = append(out, index[h])
	}
	return out
}

func wantOwners(t *testing.T, res *Result, path string, want ...int) {
	t.Helper()
	if got := owners(t, res, path); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%q: lines owned by commits %v, want %v", path, got, want)
	}
}

// matchBlame compares every text file at HEAD with git blame --first-parent.
func matchBlame(t *testing.T, dir string, res *Result) {
	t.Helper()
	compared := 0
	for _, path := range treeFiles(t, dir) {
		content, err := git{dir: dir}.output("cat-file", "blob", "HEAD:"+path)
		if err != nil {
			t.Fatal(err)
		}
		got, ok := res.FileLineOwners(path)
		if bytes.IndexByte(content, 0) >= 0 {
			if ok {
				t.Errorf("%q is binary but tracked", path)
			}
			continue
		}
		want := blameHashes(t, dir, path)
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("%q: ownership differs from blame\ngot  %v\nwant %v", path, got, want)
		}
		compared += len(want)
	}
	if compared == 0 {
		t.Fatal("no lines compared")
	}
}
