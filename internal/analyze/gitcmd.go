package analyze

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/VideoGameOutlaw/gitstrata/internal/gitlog"
)

// keepGitEnv lists the GIT_* variables that git subprocesses inherit. All
// others are dropped: variables such as GIT_DIR, GIT_INDEX_FILE, GIT_DIFF_OPTS
// or GIT_EXTERNAL_DIFF (set by hooks, for example) would redirect the analysis
// to another repository or change the diff format.
var keepGitEnv = []string{
	"GIT_CONFIG", "GIT_EXEC_PATH", "GIT_CEILING_DIRECTORIES", "GIT_DISCOVERY_ACROSS_FILESYSTEM",
	"GIT_SSH", "GIT_ASKPASS", "GIT_ALLOW_PROTOCOL", "GIT_NO_REPLACE_OBJECTS", "GIT_REPLACE_REF_BASE",
}

func gitEnv(extra ...string) []string {
	var env []string
	for _, kv := range os.Environ() {
		keep := !strings.HasPrefix(kv, "GIT_")
		for _, name := range keepGitEnv {
			// Prefixes, so that GIT_CONFIG_COUNT and GIT_SSH_COMMAND count too.
			keep = keep || strings.HasPrefix(kv, name)
		}
		if keep {
			env = append(env, kv)
		}
	}
	env = append(env,
		"GIT_OPTIONAL_LOCKS=0",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_ATTR_NOSYSTEM=1",
		"LC_ALL=C",
	)
	return append(env, extra...)
}

// git runs commands in one repository.
type git struct {
	dir string
	env []string
}

func (g git) command(ctx context.Context, args ...string) *exec.Cmd {
	// Configuration that plumbing commands honour and that would change the
	// result between machines.
	base := []string{
		"-C", g.dir,
		"-c", "core.quotePath=true",
		"-c", "core.bigFileThreshold=512m",
		"-c", "core.attributesFile=" + os.DevNull,
		"-c", "core.fsmonitor=false",
	}
	cmd := exec.CommandContext(ctx, "git", append(base, args...)...)
	cmd.Env = g.env
	if cmd.Env == nil {
		cmd.Env = gitEnv()
	}
	return cmd
}

func (g git) output(args ...string) ([]byte, error) {
	cmd := g.command(context.Background(), args...)
	var stderr tail
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, gitError(err, &stderr)
	}
	return out, nil
}

// line runs a command that prints one value.
func (g git) line(args ...string) (string, error) {
	out, err := g.output(args...)
	// Only the final newline is removed: a directory name may end in spaces.
	return strings.TrimSuffix(strings.TrimSuffix(string(out), "\n"), "\r"), err
}

func gitError(err error, stderr *tail) error {
	if msg := stderr.message(); msg != "" {
		return fmt.Errorf("git: %s", msg)
	}
	return fmt.Errorf("git: %w", err)
}

// tail keeps the last part of a process's stderr.
type tail struct{ buf []byte }

func (t *tail) Write(p []byte) (int, error) {
	t.buf = append(t.buf, p...)
	if len(t.buf) > 8192 {
		t.buf = append(t.buf[:0], t.buf[len(t.buf)-4096:]...)
	}
	return len(p), nil
}

// message returns the fatal and error lines, or everything if there are none.
func (t *tail) message() string {
	var fatal []string
	lines := strings.Split(strings.TrimSpace(string(t.buf)), "\n")
	for _, l := range lines {
		if strings.HasPrefix(l, "fatal: ") || strings.HasPrefix(l, "error: ") {
			fatal = append(fatal, l)
		}
	}
	if len(fatal) > 0 {
		lines = fatal
	}
	for i := range lines {
		lines[i] = strings.TrimPrefix(lines[i], "fatal: ")
	}
	return strings.Join(lines, "; ")
}

func resolveRepo(path string) (Repo, git, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return Repo{}, git{}, err
	}
	fi, err := os.Stat(abs)
	if err != nil {
		return Repo{}, git{}, fmt.Errorf("open %s: %w", path, err)
	}
	if !fi.IsDir() {
		return Repo{}, git{}, fmt.Errorf("%s is not a directory", path)
	}
	if _, err := exec.LookPath("git"); err != nil {
		return Repo{}, git{}, errors.New("git binary not found on PATH")
	}
	g := git{dir: abs}
	inside, root := "", ""
	out, err := g.line("rev-parse", "--is-inside-work-tree", "--show-toplevel")
	if err == nil {
		inside, root, _ = strings.Cut(out, "\n")
	}
	if inside != "true" {
		// A bare repository, or a path inside a .git directory.
		if root, err = g.line("rev-parse", "--absolute-git-dir"); err != nil {
			if strings.Contains(err.Error(), "not a git repository") {
				return Repo{}, git{}, fmt.Errorf("%s is not a git repository", abs)
			}
			return Repo{}, git{}, err // for example "dubious ownership"
		}
	}
	g.dir = root
	name := filepath.Base(root)
	if name == ".git" {
		name = filepath.Base(filepath.Dir(root))
	}
	name = strings.TrimSuffix(name, ".git")
	if name == "" || name == "." || name == string(filepath.Separator) {
		name = "repository"
	}
	return Repo{Root: gitlog.CleanText(root), Name: gitlog.CleanText(name)}, g, nil
}

func readBranch(g git) string {
	branch, err := g.line("symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return "detached"
	}
	return gitlog.CleanText(branch)
}

// emptyTree names the empty tree, which git knows without storing it. Reading
// attributes from it means that .gitattributes cannot declare text files binary
// or binary files text, and that a bare clone gives the same answer as a
// checkout. Git before 2.41 ignores the variable.
func emptyTree(head string) string {
	if len(head) == 64 {
		return "6ef19b41225c5369f1c104d45d8d85efa9b057b53b14b4b9b939dd74decc5321"
	}
	return "4b825dc642cb6eb9a060e54bf8d69288fbee4904"
}

var errNoCommits = errors.New("repository has no commits")

// readCommits reads the first-parent chain of HEAD, oldest first.
func readCommits(g git) ([]gitlog.Commit, error) {
	cmd := g.command(context.Background(), "rev-list", "--first-parent", "--reverse",
		"--encoding=UTF-8", "--format="+gitlog.CommitFormat, "HEAD", "--")
	var stderr tail
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	raw, readErr := gitlog.ReadCommits(stdout)
	_, _ = io.Copy(io.Discard, stdout)
	if err := cmd.Wait(); err != nil {
		if _, refErr := g.line("rev-parse", "--verify", "--quiet", "HEAD"); refErr != nil {
			return nil, errNoCommits
		}
		return nil, gitError(err, &stderr)
	}
	if readErr == nil && len(raw) == 0 {
		return nil, errNoCommits
	}
	return raw, readErr
}

// listTags returns the raw tag list; placeTags maps it onto the history.
func listTags(g git) string {
	out, err := g.output("for-each-ref", "--format=%(refname:lstrip=2)%00%(objectname)%00%(*objectname)", "refs/tags")
	if err != nil {
		return ""
	}
	return string(out)
}

func placeTags(list string, commits []Commit) []Tag {
	index := make(map[string]int, len(commits))
	for i, c := range commits {
		index[c.Hash] = i
	}
	var tags []Tag
	for _, line := range strings.Split(list, "\n") {
		parts := strings.Split(line, "\x00")
		if len(parts) != 3 || parts[0] == "" {
			continue
		}
		hash := parts[1]
		if parts[2] != "" {
			hash = parts[2]
		}
		if ci, ok := index[hash]; ok {
			tags = append(tags, Tag{Name: gitlog.CleanText(parts[0]), CommitIndex: ci, Hash: hash, Time: commits[ci].Time})
		}
	}
	sort.SliceStable(tags, func(i, j int) bool {
		if tags[i].CommitIndex != tags[j].CommitIndex {
			return tags[i].CommitIndex < tags[j].CommitIndex
		}
		return tags[i].Name < tags[j].Name
	})
	return tags
}
