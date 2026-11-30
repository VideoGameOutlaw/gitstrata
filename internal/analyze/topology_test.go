package analyze

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestMergeShapes(t *testing.T) {
	t.Parallel()
	base := tree{"a": text(lines("a", 8)), "b": text(lines("b", 8)), "c": text(lines("c", 8))}
	f := newFixture(t)
	root := f.commit("main", "", base) // 1

	// Both sides are merged into each other: a criss-cross.
	left := base.clone()
	left["a"] = text("left\n" + lines("a", 8))
	l := f.commit("main", "", left, root) // 2 on main
	right := base.clone()
	right["b"] = text("right\n" + lines("b", 8))
	r := f.commit("side", "", right, root)
	both := left.clone()
	both["b"] = right["b"]
	m1 := f.commit("main", "", both, l, r) // 3 on main
	m2 := f.commit("side", "", both, r, l)
	s := both.clone()
	s["b"] = text("right\n" + lines("b", 8) + "side again\n")
	r2 := f.commit("side", "", s, m2)
	m3 := f.commit("main", "", s, m1, r2) // 4

	// A merge that renames and modifies, with content that is on neither side.
	evil := s.clone()
	delete(evil, "c")
	evil["moved/c"] = text(lines("c", 8) + "evil\n")
	side3 := s.clone()
	side3["d"] = text("d\n")
	evil["d"] = side3["d"]
	evil["d2"] = text("from nowhere\n")
	r3 := f.commit("side", "", side3, r2)
	m4 := f.commit("main", "", evil, m3, r3) // 5

	// An octopus, then a merge that keeps only the first parent's tree.
	octo := evil.clone()
	var tops []int
	for i := 0; i < 4; i++ {
		br := evil.clone()
		name := fmt.Sprintf("o%d", i)
		br[name] = text(name + "\n")
		octo[name] = br[name]
		tops = append(tops, f.commit(fmt.Sprint("octo", i), "", br, m4))
	}
	m5 := f.commit("main", "", octo, append([]int{m4}, tops...)...) // 6
	junk := f.commit("junk", "", tree{"junk": text("junk\n")})
	ours := f.commit("main", "", octo, m5, junk)                        // 7, "ours"
	f.commit("main", "", tree{"a": octo["a"], "o1": text("x\n")}, ours) // 8

	dir := f.finish()
	res := mustRun(t, dir, Options{Jobs: 1})
	if len(res.Commits) != 8 || !res.Commits[5].IsMerge || res.Commits[5].Parents != 5 {
		t.Fatalf("%d commits: %+v", len(res.Commits), res.Commits[5])
	}
	if c := res.Commits[6]; c.Added != 0 || c.Deleted != 0 {
		t.Errorf("an ours merge changed lines: %+v", c)
	}
	wantOwners(t, res, "a", 2, 1, 1, 1, 1, 1, 1, 1, 1)
	wantOwners(t, res, "o1", 8)
	matchBlame(t, dir, res)

	before := filepath.Join(t.TempDir(), "before.git")
	runGit(t, nil, "clone", "-q", "--bare", dir, before)
	runGit(t, nil, "-C", before, "update-ref", "refs/heads/main", "main~1")
	res = mustRun(t, before, Options{})
	wantOwners(t, res, "b", 3, 1, 1, 1, 1, 1, 1, 1, 1, 4)
	wantOwners(t, res, "moved/c", 1, 1, 1, 1, 1, 1, 1, 1, 5)
	wantOwners(t, res, "d2", 5)
	wantOwners(t, res, "o2", 6)
	matchBlame(t, before, res)
}

func TestRenames(t *testing.T) {
	t.Parallel()
	a, b := lines("alpha", 10), lines("beta", 10)
	f := newFixture(t)
	f.chain(
		tree{"Name.txt": text(a), "swap1": text(a + "x\n"), "swap2": text(b + "y\n"), "chain": text(b), "dir/f": text(lines("dir", 9)), "gone": text(a + "g\n")},
		tree{"name.txt": text(a + "end\n"), "swap1": text(b + "y\n"), "swap2": text(a + "x\n"), "link/chain": text(b + "1\n"), "dir": text(lines("dir", 9)), "gone": entry{"120000", "x"}},
		tree{"NAME.TXT": text(a + "end\n"), "swap1": text(b + "y\n"), "swap2": text(a + "x\n"), "chain": text(b + "1\n2\n"), "dir/g": text(lines("dir", 9)), "gone": entry{"120000", "x"}},
	)
	dir := f.finish()
	res := mustRun(t, dir, Options{})
	wantOwners(t, res, "NAME.TXT", 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 2)
	wantOwners(t, res, "chain", 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 2, 3)
	wantOwners(t, res, "dir/g", 1, 1, 1, 1, 1, 1, 1, 1, 1)
	matchBlame(t, dir, res)
}

// Random histories with every kind of change, checked line by line.
func TestRandomHistoriesMatchBlame(t *testing.T) {
	t.Parallel()
	for seed := int64(1); seed <= 3; seed++ {
		rng := rand.New(rand.NewSource(seed))
		f := newFixture(t)
		serial := 0
		fresh := func(n int) []string {
			out := make([]string, n)
			for i := range out {
				serial++
				out[i] = fmt.Sprintf("line %d %x", serial, rng.Int63())
			}
			return out
		}
		files := map[string][]string{}
		for i := 0; i < 6; i++ {
			files[fmt.Sprintf("f%d", i)] = fresh(12)
		}
		snapshot := func() tree {
			tr := tree{}
			for p, ls := range files {
				body := strings.Join(ls, "\n")
				if len(ls) > 0 && len(ls)%3 != 0 {
					body += "\n"
				}
				tr[p] = entry{[]string{"100644", "100755"}[len(ls)%2], body}
			}
			return tr
		}
		pick := func() string {
			names := make([]string, 0, len(files))
			for i := 0; i < 400; i++ {
				if n := fmt.Sprintf("f%d", i); files[n] != nil {
					names = append(names, n)
				}
			}
			return names[rng.Intn(len(names))]
		}
		next := 6
		mutate := func() {
			for k := 1 + rng.Intn(3); k > 0; k-- {
				p := pick()
				ls := append([]string{}, files[p]...)
				at := rng.Intn(len(ls) + 1)
				switch rng.Intn(6) {
				case 0, 1:
					ls = append(ls[:at:at], append(fresh(1+rng.Intn(3)), ls[at:]...)...)
				case 2:
					if at < len(ls) && len(ls) > 2 {
						ls = append(ls[:at:at], ls[at+1:]...)
					}
				case 3:
					if at < len(ls) {
						ls[at] = fresh(1)[0]
					}
				case 4:
					delete(files, p)
					p = fmt.Sprintf("f%d", next)
					next++
					ls = append(ls, fresh(1)...)
				case 5:
					if len(files) > 9 {
						delete(files, p)
					}
					p = fmt.Sprintf("f%d", next)
					next++
					ls = fresh(8)
				}
				files[p] = ls
			}
		}
		head := f.commit("main", "", snapshot())
		for i := 0; i < 40; i++ {
			mutate()
			if rng.Intn(5) > 0 {
				head = f.commit("main", "", snapshot(), head)
				continue
			}
			parents := []int{head}
			for k := 1 + rng.Intn(3); k > 0; k-- {
				parents = append(parents, f.commit(fmt.Sprintf("side%d-%d", i, k), "", snapshot(), head))
			}
			mutate() // evil
			head = f.commit("main", "", snapshot(), parents...)
		}
		dir := f.finish()
		res := mustRun(t, dir, Options{Jobs: 4})
		matchBlame(t, dir, res)
		if one := mustRun(t, dir, Options{Jobs: 1}); describe(one) != describe(res) {
			t.Errorf("seed %d: the result depends on the number of workers", seed)
		}
	}
}

func TestDates(t *testing.T) {
	t.Parallel()
	body := func(n int) tree { return tree{"f": text(lines("x", n))} }
	f := newFixture(t)
	dates := []string{
		"1600000000 +0000",  // 2020-09
		"1500000000 -0800",  // 2017: before the first commit
		"1610000000 +1400",  // 2021-01
		"0 +0000",           // 1970
		"4102444800 +0000",  // 2100
		"1620000000 -1200",  // 2021-05
		"1620000000 +0530",  // same instant
		"99999999999 +0000", // year 5138
		"1640000000 +0000",  // 2021-12
	}
	last := 0
	for i, d := range dates {
		if last == 0 {
			last = f.commit("main", d, body(i+1))
		} else {
			last = f.commit("main", d, body(i+1), last)
		}
	}
	dir := f.finish()
	res := mustRun(t, dir, Options{})
	var got []string
	for _, c := range res.Commits {
		got = append(got, c.Time.Format("2006-01-02"))
	}
	want := "[2020-09-13 2020-09-13 2021-01-07 2021-01-07 2021-01-07 2021-05-03 2021-05-03 2021-05-03 2021-12-20]"
	if fmt.Sprint(got) != want {
		t.Errorf("got  %v\nwant %v", got, want)
	}
	if res.Repo.Redated != 4 {
		t.Errorf("%d commits redated, want 4", res.Repo.Redated)
	}
	if o := res.Stats.Oldest; o == nil || o.CommitIndex != 0 {
		t.Errorf("oldest line %+v", o)
	}
	since := time.Date(2021, 2, 1, 0, 0, 0, 0, time.UTC)
	for _, interval := range []string{"week", "month", "quarter", "year"} {
		mustRun(t, dir, Options{Interval: interval})
		cut := mustRun(t, dir, Options{Interval: interval, Since: &since})
		if cut.DisplayStart != 5 || cut.Layers[0].TotalSurviving != 5 || cut.Stats.TotalSurviving != 9 {
			t.Errorf("%s: since starts at %d with %+v", interval, cut.DisplayStart, cut.Layers[0])
		}
	}
}

func TestChronological(t *testing.T) {
	all := func(n int) []bool {
		out := make([]bool, n)
		for i := range out {
			out[i] = true
		}
		return out
	}
	for _, c := range []struct{ in, want []int64 }{
		{nil, []int64{}},
		{[]int64{5}, []int64{5}},
		{[]int64{1, 2, 2, 3}, []int64{1, 2, 2, 3}},
		{[]int64{1, 9, 2, 3}, []int64{1, 1, 2, 3}},
		{[]int64{5, 0, 6, 7}, []int64{5, 5, 6, 7}},
		{[]int64{9, 1, 2, 3}, []int64{1, 1, 2, 3}},
	} {
		if got := chronological(c.in, all(len(c.in))); fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("%v: got %v want %v", c.in, got, c.want)
		}
	}
	if got := chronological([]int64{0, 4, 0, 5}, []bool{false, true, false, true}); fmt.Sprint(got) != "[4 4 4 5]" {
		t.Errorf("unusable dates: %v", got)
	}
	rng := rand.New(rand.NewSource(3))
	for iter := 0; iter < 200; iter++ {
		in := make([]int64, 1+rng.Intn(9))
		for i := range in {
			in[i] = int64(rng.Intn(6))
		}
		got := chronological(in, all(len(in)))
		best, kept := 0, 0
		for mask := 0; mask < 1<<len(in); mask++ {
			n, prev, ok := 0, int64(-1), true
			for i, v := range in {
				if mask>>i&1 == 1 {
					ok = ok && v >= prev
					prev = v
					n++
				}
			}
			if ok && n > best {
				best = n
			}
		}
		for i, v := range got {
			if v == in[i] {
				kept++
			}
			if i > 0 && v < got[i-1] {
				t.Fatalf("%v: %v decreases", in, got)
			}
		}
		if kept < best {
			t.Fatalf("%v: kept %d of %d in %v", in, kept, best, got)
		}
	}
}

// A commit object without a committer date is corrupt, but real repositories
// have them and git reads them.
func TestCorruptCommitDate(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.chain(tree{"f": text("1\n")}, tree{"f": text("1\n2\n")})
	dir := f.finish()
	tr := strings.TrimSpace(runGit(t, nil, "-C", dir, "rev-parse", "main~1^{tree}"))
	parent := strings.TrimSpace(runGit(t, nil, "-C", dir, "rev-parse", "main"))
	raw := fmt.Sprintf("tree %s\nparent %s\nauthor A\ncommitter A <a@b> nonsense\n\n\x1b]0;bad\x07 \xff\n", tr, parent)
	id := strings.TrimSpace(runGit(t, []byte(raw), "-C", dir, "hash-object", "-t", "commit", "-w", "--stdin", "--literally"))
	runGit(t, nil, "-C", dir, "update-ref", "refs/heads/main", id)
	res := mustRun(t, dir, Options{By: "author"})
	c := res.Commits[2]
	if c.Author != "" || !c.Redated || !c.Time.Equal(res.Commits[1].Time) || strings.ContainsAny(c.Subject, "\x1b\x07") || !utf8.ValidString(c.Subject) {
		t.Errorf("%+v", c)
	}
	wantOwners(t, res, "f", 1)
}

func TestEmptyCommitsAndTrees(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.chain(tree{}, tree{}, tree{"f": text("1\n")}, tree{"f": text("1\n")}, tree{}, tree{"f": text("1\n2\n")})
	res := mustRun(t, f.finish(), Options{})
	if len(res.Snapshots) != 6 || res.Snapshots[4].Total != 0 {
		t.Fatalf("%+v", res.Snapshots)
	}
	wantOwners(t, res, "f", 6, 6)
	g := newFixture(t)
	g.chain(tree{}, tree{"b": text("\x00")})
	res = mustRun(t, g.finish(), Options{})
	if res.Stats.TotalSurviving != 0 || len(res.Layers) != 0 {
		t.Fatalf("%+v", res.Stats)
	}
}

func TestRepositoryForms(t *testing.T) {
	t.Parallel()
	for _, objects := range []string{"sha1", "sha256"} {
		f := newFixture(t)
		f.objects = objects
		f.chain(
			tree{"a/f": text(lines("x", 4)), ".mailmap": text("Canonical <ada@example.com>\n")},
			tree{"a/g": text(lines("x", 4) + "more\n"), ".mailmap": text("Canonical <ada@example.com>\n")},
		)
		dir := f.finish()
		runGit(t, nil, "-C", dir, "tag", "-a", "-m", "m", "v1", "main~1")
		want := mustRun(t, dir, Options{By: "author"})
		wantOwners(t, want, "a/g", 1, 1, 1, 1, 2)
		if len(want.Tags) != 1 || want.Tags[0].CommitIndex != 0 || want.Repo.Branch != "main" || want.Repo.Name != "fix" {
			t.Errorf("%s: %+v %+v", objects, want.Tags, want.Repo)
		}
		names := ""
		for _, l := range want.Layers {
			names += l.Label + ";"
		}
		if !strings.Contains(names, "Canonical") || strings.Contains(names, "Ada") {
			t.Errorf("%s: bare repository ignores .mailmap: %s", objects, names)
		}

		clone := filepath.Join(t.TempDir(), "with space ")
		runGit(t, nil, "clone", "-q", dir, clone)
		linked := filepath.Join(t.TempDir(), "linked")
		runGit(t, nil, "-C", clone, "worktree", "add", "-q", "--detach", linked)
		for _, p := range []string{clone, filepath.Join(clone, "a"), filepath.Join(clone, ".git"), linked, filepath.Join(dir, "objects")} {
			got := mustRun(t, p, Options{By: "author"})
			if describe(got) != describe(want) {
				t.Errorf("%s: %s differs", objects, p)
			}
			if p == linked && got.Repo.Branch != "detached" {
				t.Errorf("branch %q", got.Repo.Branch)
			}
		}
	}
}

func TestReplaceRefsAndGrafts(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.chain(tree{"f": text("1\n2\n")}, tree{"f": text("1\n2\n3\n")}, tree{"f": text("1\n2\n3\n4\n")})
	f.commit("old", "1500000000 +0000", tree{"f": text("1\n")})
	dir := f.finish()
	rev := func(s string) string { return strings.TrimSpace(runGit(t, nil, "-C", dir, "rev-parse", s)) }

	runGit(t, nil, "-C", dir, "replace", "--graft", "main~2", "old")
	res := mustRun(t, dir, Options{})
	if len(res.Commits) != 4 {
		t.Fatalf("%d commits with a replacement", len(res.Commits))
	}
	wantOwners(t, res, "f", 1, 2, 3, 4)
	matchBlame(t, dir, res)
	runGit(t, nil, "-C", dir, "replace", "-d", rev("main~2"))

	if err := os.MkdirAll(filepath.Join(dir, "info"), 0o755); err != nil {
		t.Fatal(err)
	}
	graft := rev("main") + " " + rev("old") + "\n"
	if err := os.WriteFile(filepath.Join(dir, "info", "grafts"), []byte(graft), 0o644); err != nil {
		t.Fatal(err)
	}
	res = mustRun(t, dir, Options{})
	if len(res.Commits) != 2 {
		t.Fatalf("%d commits with a graft", len(res.Commits))
	}
	wantOwners(t, res, "f", 1, 2, 2, 2)
}
