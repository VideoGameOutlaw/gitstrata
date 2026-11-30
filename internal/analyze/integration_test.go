package analyze

import (
	"bytes"
	"encoding/hex"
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

func isBlameHash(s string) bool {
	if len(s) != 40 && len(s) != 64 {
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
