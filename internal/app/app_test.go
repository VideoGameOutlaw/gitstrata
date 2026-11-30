package app

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestReorderArgs(t *testing.T) {
	got := reorderArgs([]string{"repo", "--width", "70", "--json"})
	want := []string{"--width", "70", "--json", "--", "repo"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	got = reorderArgs([]string{"repo", "--by", "author", "--exclude", "vendor/**", "--theme", "night"})
	want = []string{"--by", "author", "--exclude", "vendor/**", "--theme", "night", "--", "repo"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	got = reorderArgs([]string{"--width=70", "repo", "--no-color"})
	want = []string{"--width=70", "--no-color", "--", "repo"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestVersion(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := Main([]string{"--version"}, &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), "gitstrata") {
		t.Fatalf("code %d out %q err %q", code, out.String(), errBuf.String())
	}
}

func TestEmptyRepositoryMessage(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	dir := t.TempDir()
	if err := exec.Command("git", "-C", dir, "init", "-q", "-b", "main").Run(); err != nil {
		t.Fatal(err)
	}
	var out, errBuf bytes.Buffer
	code := Main([]string{dir}, &out, &errBuf)
	if code == 0 {
		t.Fatal("expected failure")
	}
	if !strings.Contains(errBuf.String(), "no commits") {
		t.Fatalf("stderr: %q", errBuf.String())
	}
}

func TestBadOptions(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := Main([]string{"--by", "nonsense"}, &out, &errBuf); code != 2 {
		t.Fatalf("code %d", code)
	}
	errBuf.Reset()
	if code := Main([]string{"--theme", "neon"}, &out, &errBuf); code != 2 {
		t.Fatalf("code %d", code)
	}
	errBuf.Reset()
	if code := Main([]string{"--since", "someday"}, &out, &errBuf); code != 2 {
		t.Fatalf("code %d", code)
	}
}

func TestOneCommitCLI(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q", "-b", "main")
	run("config", "user.name", "Test")
	run("config", "user.email", "test@example.com")
	run("config", "commit.gpgsign", "false")
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "-A")
	run("commit", "-q", "-m", "only")
	var out, errBuf bytes.Buffer
	code := Main([]string{dir, "--width", "56", "--no-color"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("code %d stderr %q", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "GITSTRATA") {
		t.Fatalf("missing terminal view: %q", out.String())
	}
}
