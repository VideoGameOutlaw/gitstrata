package analyze

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Nothing in the user's configuration or environment may change the result.
func TestHostileConfigurationAndEnvironment(t *testing.T) {
	a := lines("a", 12)
	f := newFixture(t)
	f.chain(
		tree{"d/caf\xc3\xa9 x": text(a), "k": text("\x00"), "m": entry{"160000", strings.Repeat("a", 40)}, "x.txt": text(a)},
		tree{"d/moved": text(a + "b\n"), "k": text("\x00\x01"), "m": entry{"160000", strings.Repeat("b", 40)}, "x.txt": text("0\n" + lines("a", 5) + "new\n" + lines("a", 12))},
		tree{"d/moved": text(a + "b\nc\n"), "copy": text(a + "b\n"), "k": text("\x00\x01"), "x.txt": text(lines("a", 5) + "new\n" + lines("a", 12))},
	)
	dir := f.finish()
	want := mustRun(t, dir, Options{})

	tmp := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(tmp, name)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	attrs := write("attrs", "* -diff\n")
	order := write("order", "x*\n")
	config := write("config", `
[diff]
	noprefix = true
	mnemonicPrefix = true
	external = /bin/false
	renames = copies
	renameLimit = 1
	context = 5
	interHunkContext = 20
	orderFile = `+order+`
	submodule = diff
	algorithm = patience
	indentHeuristic = false
	relative = true
	ignoreSubmodules = all
	wsErrorHighlight = all
	colorMoved = zebra
	suppressBlankEmpty = true
[color]
	ui = always
[core]
	quotePath = false
	attributesFile = `+attrs+`
	autocrlf = true
	pager = /bin/false
	bigFileThreshold = 1
[log]
	showRoot = false
	showSignature = true
	diffMerges = off
	follow = true
[format]
	pretty = oneline
[i18n]
	logOutputEncoding = UTF-16
[diff "d"]
	textconv = /bin/false
	command = /bin/false
[alias]
	diff-tree = "!false"
`)
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	for k, v := range map[string]string{
		"GIT_DIR": "/nonexistent", "GIT_WORK_TREE": "/nonexistent", "GIT_INDEX_FILE": "/nonexistent",
		"GIT_OBJECT_DIRECTORY": "/nonexistent", "GIT_DIFF_OPTS": "--unified=3", "GIT_EXTERNAL_DIFF": "/bin/false",
		"GIT_PAGER": "/bin/false", "GIT_TRACE": "1", "GIT_NAMESPACE": "other", "GIT_COMMON_DIR": "/nonexistent",
		"GIT_SHALLOW_FILE": "/nonexistent", "GIT_LITERAL_PATHSPECS": "1", "GIT_ATTR_SOURCE": "HEAD", "LC_ALL": "de_DE.UTF-8",
	} {
		t.Setenv(k, v)
	}
	got := mustRun(t, dir, Options{})
	if describe(got) != describe(want) {
		t.Errorf("result depends on configuration:\n%s\nwant\n%s", describe(got), describe(want))
	}
	wantOwners(t, got, "d/moved", 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 2, 3)
	wantOwners(t, got, "copy", 3, 3, 3, 3, 3, 3, 3, 3, 3, 3, 3, 3, 3)
}

// A git process that dies, or that stops early but claims success, must be an
// error and never a section with missing lines.
func TestGitFailures(t *testing.T) {
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not available")
	}
	f := newFixture(t)
	var trees []tree
	for i := 1; i <= 40; i++ {
		trees = append(trees, tree{"f": text(lines("x", i)), "g": text(strings.Repeat("y\n", i))})
	}
	f.chain(trees...)
	dir := f.finish()
	mustRun(t, dir, Options{})

	shim := t.TempDir()
	path := os.Getenv("PATH")
	for name, c := range map[string]struct{ when, do, want string }{
		"killed":            {"-p", `head -c 1 >/dev/null; printf '\0001234'; kill -9 $$`, "killed"},
		"truncated success": {"-p", `head -c 1 >/dev/null; printf '\0001234'; exit 0`, "ended early"},
		"message":           {"-p", `echo "fatal: unable to read abc" >&2; exit 128`, "unable to read abc"},
		"tree pass":         {"--raw", `head -c 1 >/dev/null; printf '\0001234'; exit 0`, "ended early"},
		"garbage":           {"-p", `echo nonsense; cat >/dev/null`, "unexpected diff output"},
		"blobs":             {"--batch", `exit 0`, "ended early"},
	} {
		script := "#!/bin/sh\nREAL=" + real + "\nfor a in \"$@\"; do if [ \"$a\" = \"" + c.when + "\" ]; then " + c.do + "; exit; fi; done\nexec \"$REAL\" \"$@\"\n"
		if err := os.WriteFile(filepath.Join(shim, "git"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", shim+string(os.PathListSeparator)+path)
		_, err := Run(dir, Options{Jobs: 2})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got error %v", name, err)
		}
	}
	t.Setenv("PATH", path)

	// A missing object is reported with git's own words.
	broken := newFixture(t)
	broken.chain(tree{"f": text("1\n")}, tree{"f": text("1\n2\n")}, tree{"f": text("3\n")})
	bdir := broken.finish()
	blob := strings.TrimSpace(runGit(t, nil, "-C", bdir, "rev-parse", "main~1:f"))
	packs, _ := filepath.Glob(filepath.Join(bdir, "objects", "pack", "*.pack"))
	for _, p := range packs {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range []string{p, strings.TrimSuffix(p, ".pack") + ".idx"} {
			if err := os.Remove(f); err != nil {
				t.Fatal(err)
			}
		}
		runGit(t, data, "-C", bdir, "unpack-objects", "-q")
	}
	if err := os.Remove(filepath.Join(bdir, "objects", blob[:2], blob[2:])); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(bdir, Options{}); err == nil || !strings.Contains(err.Error(), blob) {
		t.Errorf("missing blob: got %v", err)
	}
}

func TestCorruptHead(t *testing.T) {
	f := newFixture(t)
	f.chain(tree{"f": text("1\n")})
	dir := f.finish()
	if err := os.WriteFile(filepath.Join(dir, "refs", "heads", "main"), []byte(strings.Repeat("1", 40)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(dir, Options{}); err == nil || strings.Contains(err.Error(), "no commits") {
		t.Errorf("a dangling HEAD is not an empty repository: %v", err)
	}
}
