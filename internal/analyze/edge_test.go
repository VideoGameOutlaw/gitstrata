package analyze

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestEmptyRepository(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	dir := t.TempDir()
	cmd := exec.Command("git", "-C", dir, "init", "-q", "-b", "main")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	_, err := Run(dir, Options{})
	if err == nil || !strings.Contains(err.Error(), "no commits") {
		t.Fatalf("got %v", err)
	}
}

func TestNotARepository(t *testing.T) {
	dir := t.TempDir()
	_, err := Run(dir, Options{})
	if err == nil || !strings.Contains(err.Error(), "not a git repository") {
		t.Fatalf("got %v", err)
	}
}

func TestOneCommitRepository(t *testing.T) {
	g := newTestRepo(t, 17)
	g.files["main.go"] = []string{"package main", "func main() {}"}
	g.commit("only commit")
	res, err := Run(g.dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Commits) != 1 || len(res.Snapshots) != 1 {
		t.Fatalf("commits=%d snapshots=%d", len(res.Commits), len(res.Snapshots))
	}
	if len(res.Layers) != 1 || res.Stats.TotalSurviving != 2 {
		t.Fatalf("layers=%d surviving=%d", len(res.Layers), res.Stats.TotalSurviving)
	}
	if !res.Stats.HalfLife.IsCensored {
		t.Fatalf("one-commit half-life should be censored: %+v", res.Stats.HalfLife)
	}
}

func TestByModesAndSince(t *testing.T) {
	g := newTestRepo(t, 7)
	g.files["src/main.go"] = []string{"package main", "func main() {}"}
	g.files["docs/notes.md"] = []string{"# Notes", "first"}
	g.commit("one")
	g.files["src/main.go"] = append(g.files["src/main.go"], "var x = 1")
	g.commit("two")
	g.files["tools/check.py"] = []string{"print('check')", "value = 1"}
	g.commit("three")
	g.files["src/main.go"] = append(g.files["src/main.go"], "var y = 2")
	g.commit("four")
	g.files["tools/check.py"] = append(g.files["tools/check.py"], "value = 2")
	g.commit("five")
	g.files["docs/notes.md"] = append(g.files["docs/notes.md"], "second")
	g.commit("six")
	g.files[".mailmap"] = []string{"Canonical Ada <ada@example.com>"}
	g.commit("mailmap")

	mailmapRes, err := Run(g.dir, Options{By: "author"})
	if err != nil {
		t.Fatal(err)
	}
	sawCanonical, sawOld := false, false
	for _, l := range mailmapRes.Layers {
		if l.Label == "Canonical Ada" {
			sawCanonical = true
		}
		if l.Label == "Ada Voss" {
			sawOld = true
		}
	}
	if !sawCanonical || sawOld {
		t.Fatalf("mailmap not applied: %+v", mailmapRes.Layers)
	}

	langRes, err := Run(g.dir, Options{By: "lang"})
	if err != nil {
		t.Fatal(err)
	}
	labels := map[string]bool{}
	for _, l := range langRes.Layers {
		labels[l.Label] = true
		if l.Kind != "lang" {
			t.Fatalf("kind %q", l.Kind)
		}
	}
	if !labels["Go"] || !labels["Python"] || !labels["Markdown"] {
		t.Fatalf("languages: %v", labels)
	}
	excluded, err := Run(g.dir, Options{By: "lang", Exclude: []string{"docs/**", "*.md"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range excluded.Layers {
		if l.Label == "Markdown" {
			t.Fatalf("excluded markdown still present")
		}
	}
	if excluded.Stats.TotalSurviving >= langRes.Stats.TotalSurviving {
		t.Fatalf("exclude did not reduce lines: %d vs %d", excluded.Stats.TotalSurviving, langRes.Stats.TotalSurviving)
	}

	authorRes, err := Run(g.dir, Options{By: "author", Anonymize: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range authorRes.Layers {
		if !strings.HasPrefix(l.Label, "Author ") {
			t.Fatalf("not anonymised: %q", l.Label)
		}
	}

	dirRes, err := Run(g.dir, Options{By: "dir"})
	if err != nil {
		t.Fatal(err)
	}
	dirs := map[string]bool{}
	for _, l := range dirRes.Layers {
		dirs[l.Label] = true
	}
	if !dirs["src"] || !dirs["docs"] || !dirs["tools"] {
		t.Fatalf("directories: %v", dirs)
	}

	periodRes, err := Run(g.dir, Options{By: "period", Interval: "month"})
	if err != nil {
		t.Fatal(err)
	}
	if len(periodRes.Commits) < 6 {
		t.Fatalf("commits: %d", len(periodRes.Commits))
	}
	since := periodRes.Commits[3].Time
	sinceRes, err := Run(g.dir, Options{By: "period", Interval: "month", Since: &since})
	if err != nil {
		t.Fatal(err)
	}
	if len(sinceRes.Snapshots) == 0 {
		t.Fatal("no snapshots after since")
	}
	if sinceRes.Snapshots[0].Time.Before(since) {
		t.Fatalf("first snapshot %v before since %v", sinceRes.Snapshots[0].Time, since)
	}
	foundBasement := false
	for _, l := range sinceRes.Layers {
		if l.Kind == "basement" {
			foundBasement = true
		}
	}
	if !foundBasement {
		t.Fatal("expected a basement layer for pre-since lines")
	}
	if sinceRes.Stats.HalfLife.Total == 0 {
		t.Fatal("expected Kaplan-Meier observations")
	}
}

func TestShallowClone(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	src := newTestRepo(t, 13)
	src.files["a.go"] = []string{"package a", "var A = 1"}
	src.commit("one")
	src.files["b.go"] = []string{"package b", "var B = 2"}
	src.commit("two")
	src.files["a.go"] = append(src.files["a.go"], "var C = 3")
	src.commit("three")
	src.files["b.go"] = append(src.files["b.go"], "var D = 4")
	src.commit("four")

	dst := t.TempDir()
	_ = os.RemoveAll(dst)
	cmd := exec.Command("git", "clone", "-q", "--depth", "1", "file://"+filepath.ToSlash(src.dir), dst)
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C", "GIT_ALLOW_PROTOCOL=file")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("clone: %v\n%s", err, out)
	}
	res, err := Run(dst, Options{By: "period"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Commits) != 1 {
		t.Fatalf("shallow commits: %d", len(res.Commits))
	}
	if res.Stats.TotalSurviving == 0 {
		t.Fatal("expected surviving lines in shallow clone")
	}
}
