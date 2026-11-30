package analyze

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

type testRepo struct {
	t     *testing.T
	dir   string
	files map[string][]string
	day   int
	seed  int64
}

func newTestRepo(t *testing.T, seed int64) *testRepo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	dir := t.TempDir()
	g := &testRepo{t: t, dir: dir, files: make(map[string][]string), seed: seed}
	g.git("init", "-q", "-b", "main")
	g.git("config", "user.name", "Test")
	g.git("config", "user.email", "test@example.com")
	g.git("config", "commit.gpgsign", "false")
	g.git("config", "tag.gpgSign", "false")
	g.git("config", "core.fsync", "none")
	g.git("config", "gc.auto", "0")
	return g
}

func (g *testRepo) env() []string {
	day := g.day
	date := time.Date(2020, 1, 6, 9, 0, 0, 0, time.UTC).AddDate(0, 0, day).Format(time.RFC3339)
	authors := []struct{ name, email string }{
		{"Ada Voss", "ada@example.com"},
		{"Emil Kryger", "emil@example.com"},
		{"Junko Hale", "junko@example.com"},
	}
	a := authors[day%len(authors)]
	return append(os.Environ(),
		"GIT_AUTHOR_NAME="+a.name, "GIT_AUTHOR_EMAIL="+a.email,
		"GIT_COMMITTER_NAME="+a.name, "GIT_COMMITTER_EMAIL="+a.email,
		"GIT_AUTHOR_DATE="+date, "GIT_COMMITTER_DATE="+date,
		"GIT_OPTIONAL_LOCKS=0", "LC_ALL=C",
	)
}

func (g *testRepo) git(args ...string) string {
	g.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", g.dir}, args...)...)
	cmd.Env = g.env()
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		g.t.Fatalf("git %v: %v\n%s", args, err, stderr.String())
	}
	return stdout.String()
}

func (g *testRepo) write(path string) {
	g.t.Helper()
	full := filepath.Join(g.dir, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		g.t.Fatal(err)
	}
	content := strings.Join(g.files[path], "\n")
	if len(g.files[path]) > 0 {
		content += "\n"
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		g.t.Fatal(err)
	}
}

func (g *testRepo) writeAll() {
	for p := range g.files {
		g.write(p)
	}
}

func (g *testRepo) commit(subject string) {
	g.t.Helper()
	g.writeAll()
	g.git("add", "-A")
	g.git("commit", "-q", "--allow-empty", "-m", subject)
	g.day++
}

func (g *testRepo) paths() []string {
	out := make([]string, 0, len(g.files))
	for p := range g.files {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

func randomLines(rng *rand.Rand, n, base int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("line_%d_%d := value_%d", base, i, rng.Intn(1000))
	}
	return out
}

func cloneFiles(in map[string][]string) map[string][]string {
	out := make(map[string][]string, len(in))
	for k, v := range in {
		out[k] = append([]string(nil), v...)
	}
	return out
}

func (g *testRepo) build() {
	rng := rand.New(rand.NewSource(g.seed))
	g.files["src/main.go"] = []string{"package main", "", "func main() {", "\tprintln(\"hello\")", "}"}
	g.files["src/util.go"] = []string{"package main", "", "func add(a, b int) int {", "\treturn a + b", "}"}
	g.files["docs/notes.md"] = []string{"# Notes", "", "A small synthetic repository."}
	g.files["src/with space.txt"] = []string{"alpha", "beta", "gamma"}
	g.files["docs/café.md"] = []string{"café", "croissant"}
	g.commit("initial section")

	mergeDone := false
	step := 0
	for commits := 0; commits < 24; commits++ {
		step++
		if !mergeDone && step == 10 {
			g.doMerge(rng)
			mergeDone = true
			continue
		}
		action := rng.Intn(5)
		paths := g.paths()
		switch {
		case action == 0 && len(paths) > 0:
			p := paths[rng.Intn(len(paths))]
			lines := g.files[p]
			switch rng.Intn(3) {
			case 0:
				lines = append(lines, randomLines(rng, 1+rng.Intn(4), step)...)
			case 1:
				if len(lines) > 0 {
					lines[rng.Intn(len(lines))] = fmt.Sprintf("revised_%d_%d", step, rng.Intn(100))
				}
			case 2:
				if len(lines) > 2 {
					cut := rng.Intn(len(lines)/2) + 1
					lines = append(lines[:cut], lines[cut+rng.Intn(len(lines)-cut):]...)
				}
			}
			g.files[p] = lines
		case action == 1 || len(paths) < 2:
			p := fmt.Sprintf("src/gen_%d_%d.go", g.seed, step)
			g.files[p] = randomLines(rng, 2+rng.Intn(8), step)
		case action == 2 && len(paths) >= 2:
			p := paths[rng.Intn(len(paths))]
			delete(g.files, p)
			_ = os.Remove(filepath.Join(g.dir, filepath.FromSlash(p)))
		case action == 3 && len(paths) >= 2:
			old := paths[rng.Intn(len(paths))]
			if strings.HasSuffix(old, "/") {
				break
			}
			newp := fmt.Sprintf("moved/%d_%s", step, filepath.Base(old))
			g.files[newp] = g.files[old]
			delete(g.files, old)
			_ = os.MkdirAll(filepath.Join(g.dir, "moved"), 0o755)
			_ = os.Rename(filepath.Join(g.dir, filepath.FromSlash(old)), filepath.Join(g.dir, filepath.FromSlash(newp)))
		default:
			p := paths[rng.Intn(len(paths))]
			lines := append([]string(nil), g.files[p]...)
			lines = append(lines, randomLines(rng, 2+rng.Intn(5), step)...)
			g.files[p] = lines
		}
		g.commit(fmt.Sprintf("step %d", step))
	}
}

func (g *testRepo) doMerge(rng *rand.Rand) {
	paths := g.paths()
	x := paths[rng.Intn(len(paths))]
	y := paths[rng.Intn(len(paths))]
	for y == x && len(paths) > 1 {
		y = paths[rng.Intn(len(paths))]
	}

	mainFiles := cloneFiles(g.files)
	sideFiles := cloneFiles(g.files)

	g.git("checkout", "-q", "-b", "side")
	g.files = sideFiles
	g.files[x] = append(g.files[x], randomLines(rng, 3, 900)...)
	g.commit("side: edit " + x)
	sideX := append([]string(nil), g.files[x]...)

	g.git("checkout", "-q", "main")
	g.files = mainFiles
	g.files[y] = append(g.files[y], randomLines(rng, 3, 901)...)
	g.commit("main: edit " + y)

	g.git("merge", "--no-ff", "-q", "side", "-m", "merge side")
	g.day++
	g.files[x] = sideX
}

func isBlameHash(s string) bool {
	if len(s) != 40 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func blameHashes(t *testing.T, dir, path string) []string {
	t.Helper()
	cmd := exec.Command("git", "-C", dir, "blame", "--first-parent", "--line-porcelain", "HEAD", "--", path)
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("blame %s: %v", path, err)
	}
	var hashes []string
	for _, line := range strings.Split(string(out), "\n") {
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) > 0 && isBlameHash(fields[0]) {
			hashes = append(hashes, fields[0])
		}
	}
	return hashes
}

func treeFiles(t *testing.T, dir string) []string {
	t.Helper()
	cmd := exec.Command("git", "-C", dir, "ls-tree", "-r", "-z", "--full-tree", "HEAD")
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("ls-tree: %v", err)
	}
	var files []string
	for _, entry := range bytes.Split(out, []byte{0}) {
		if len(entry) == 0 {
			continue
		}
		meta, path, ok := strings.Cut(string(entry), "\t")
		if !ok {
			continue
		}
		fields := strings.Fields(meta)
		if len(fields) < 2 || fields[1] != "blob" {
			continue
		}
		if fields[0] != "100644" && fields[0] != "100755" {
			continue
		}
		files = append(files, path)
	}
	sort.Strings(files)
	return files
}

func TestOwnershipMatchesFirstParentBlame(t *testing.T) {
	for _, seed := range []int64{11, 47} {
		seed := seed
		t.Run(fmt.Sprintf("seed_%d", seed), func(t *testing.T) {
			g := newTestRepo(t, seed)
			g.build()
			res, err := Run(g.dir, Options{By: "period", Interval: "month"})
			if err != nil {
				t.Fatal(err)
			}
			files := treeFiles(t, g.dir)
			compared := 0
			for _, path := range files {
				content, err := gitOutput(g.dir, "show", "HEAD:"+path)
				if err != nil {
					t.Fatalf("show %s: %v", path, err)
				}
				if bytes.IndexByte(content, 0) >= 0 {
					continue
				}
				want := blameHashes(t, g.dir, path)
				got, ok := res.FileLineOwners(path)
				if !ok {
					if len(want) == 0 {
						continue
					}
					t.Fatalf("%s is tracked by git but missing from the model (%d lines)", path, len(want))
				}
				if len(got) != len(want) {
					t.Fatalf("%s: got %d lines want %d", path, len(got), len(want))
				}
				for i := range got {
					if got[i] != want[i] {
						t.Fatalf("%s line %d: got %s want %s", path, i+1, shortHash(got[i]), shortHash(want[i]))
					}
				}
				compared++
			}
			if compared == 0 {
				t.Fatal("no files compared")
			}
			// Invariants across the coloured section.
			for i, s := range res.Snapshots {
				sum := 0
				for _, v := range s.Counts {
					if v < 0 {
						t.Fatalf("snapshot %d has negative count", i)
					}
					sum += int(v)
				}
				if sum != s.Total {
					t.Fatalf("snapshot %d: counts sum %d total %d", i, sum, s.Total)
				}
			}
			if len(res.Snapshots) > 0 && res.Snapshots[len(res.Snapshots)-1].Total != res.Stats.TotalSurviving {
				t.Fatalf("final total mismatch")
			}
			if res.Stats.Oldest == nil || res.Stats.TotalSurviving == 0 {
				t.Fatalf("expected oldest line")
			}
		})
	}
}
