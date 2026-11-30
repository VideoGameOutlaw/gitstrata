package analyze

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func gitEnv() []string {
	env := os.Environ()
	env = append(env,
		"GIT_OPTIONAL_LOCKS=0",
		"GIT_PAGER=cat",
		"GIT_TERMINAL_PROMPT=0",
		"LC_ALL=C",
	)
	return env
}

func gitArgs(dir string, args ...string) []string {
	out := []string{"-C", dir}
	return append(out, args...)
}

func gitOutput(dir string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", gitArgs(dir, args...)...)
	cmd.Env = gitEnv()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, errors.New(msg)
	}
	return out, nil
}

type stream struct {
	cmd    *exec.Cmd
	stdout io.ReadCloser
	stderr *bytes.Buffer
}

func openStream(dir string, args ...string) (*stream, error) {
	cmd := exec.Command("git", gitArgs(dir, args...)...)
	cmd.Env = gitEnv()
	var errBuf bytes.Buffer
	cmd.Stderr = &errBuf
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &stream{cmd: cmd, stdout: stdout, stderr: &errBuf}, nil
}

func (s *stream) Close() error {
	_, _ = io.Copy(io.Discard, s.stdout)
	err := s.cmd.Wait()
	if err != nil {
		msg := strings.TrimSpace(s.stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return errors.New(msg)
	}
	return nil
}

func resolveRepo(path string) (Repo, string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return Repo{}, "", err
	}
	fi, err := os.Stat(abs)
	if err != nil {
		return Repo{}, "", fmt.Errorf("open %s: %w", path, err)
	}
	if !fi.IsDir() {
		return Repo{}, "", fmt.Errorf("%s is not a directory", path)
	}
	if _, err := exec.LookPath("git"); err != nil {
		return Repo{}, "", errors.New("git binary not found on PATH")
	}
	if _, err := gitOutput(abs, "rev-parse", "--git-dir"); err != nil {
		return Repo{}, "", fmt.Errorf("%s is not a git repository", abs)
	}
	bare, _ := gitOutput(abs, "rev-parse", "--is-bare-repository")
	root := abs
	if strings.TrimSpace(string(bare)) != "true" {
		if top, err := gitOutput(abs, "rev-parse", "--show-toplevel"); err == nil {
			root = strings.TrimSpace(string(top))
		}
	}
	if _, err := gitOutput(root, "rev-parse", "--verify", "HEAD"); err != nil {
		return Repo{}, "", errors.New("repository has no commits")
	}
	head, err := gitOutput(root, "rev-parse", "HEAD")
	if err != nil {
		return Repo{}, "", err
	}
	branch := ""
	if b, err := gitOutput(root, "rev-parse", "--abbrev-ref", "HEAD"); err == nil {
		branch = strings.TrimSpace(string(b))
	}
	name := filepath.Base(root)
	if name == ".git" {
		name = filepath.Base(filepath.Dir(root))
	}
	name = strings.TrimSuffix(name, ".git")
	if name == "" || name == "." {
		name = "repository"
	}
	repo := Repo{Root: root, Name: name, Head: strings.TrimSpace(string(head)), Branch: branch}
	return repo, root, nil
}

func readTags(root string, commits []Commit) []Tag {
	out, err := gitOutput(root, "for-each-ref", "--format=%(refname:short)%00%(objectname)%00%(*objectname)", "refs/tags")
	if err != nil {
		return nil
	}
	byHash := make(map[string][]string)
	for _, line := range strings.Split(string(out), "\n") {
		parts := strings.Split(strings.TrimSuffix(line, "\r"), "\x00")
		if len(parts) != 3 || parts[0] == "" {
			continue
		}
		hash := parts[1]
		if parts[2] != "" {
			hash = parts[2]
		}
		byHash[hash] = append(byHash[hash], parts[0])
	}
	index := make(map[string]int, len(commits))
	for i, c := range commits {
		index[c.Hash] = i
	}
	var tags []Tag
	for hash, names := range byHash {
		ci, ok := index[hash]
		if !ok {
			continue
		}
		for _, name := range names {
			tags = append(tags, Tag{Name: name, CommitIndex: ci, Hash: hash, Time: commits[ci].Time})
		}
	}
	sortTags(tags)
	return tags
}

func sortTags(tags []Tag) {
	for i := 1; i < len(tags); i++ {
		for j := i; j > 0; j-- {
			if tags[j].CommitIndex < tags[j-1].CommitIndex ||
				(tags[j].CommitIndex == tags[j-1].CommitIndex && tags[j].Name < tags[j-1].Name) {
				tags[j], tags[j-1] = tags[j-1], tags[j]
				continue
			}
			break
		}
	}
}
