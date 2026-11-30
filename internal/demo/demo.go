// Package demo builds a deterministic synthetic repository for the
// documentation images. It is not used by the analyser.
package demo

import (
	"bytes"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

var authors = []struct{ name, email string }{
	{"Ada Voss", "ada@voss.example"},
	{"Emil Kryger", "emil@kryger.example"},
	{"Junko Hale", "junko@hale.example"},
	{"Rafael Okonkwo", "rafael@okonkwo.example"},
}

type builder struct {
	dir   string
	files map[string][]string
	rng   *rand.Rand
	seed  int64
	index int
	start time.Time
	step  time.Duration
}

// Generate writes a synthetic repository into dir. The directory is replaced.
func Generate(dir string, seed int64, commits int) error {
	if dir == "" {
		return fmt.Errorf("empty output directory")
	}
	if commits < 60 {
		commits = 60
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	b := &builder{
		dir:   dir,
		files: make(map[string][]string),
		rng:   rand.New(rand.NewSource(seed)),
		seed:  seed,
		start: time.Date(2020, 2, 3, 9, 0, 0, 0, time.UTC),
		step:  (time.Date(2025, 12, 8, 17, 0, 0, 0, time.UTC).Sub(time.Date(2020, 2, 3, 9, 0, 0, 0, time.UTC))) / time.Duration(commits-1),
	}
	if err := b.git("init", "-q", "-b", "main"); err != nil {
		return err
	}
	if err := b.git("config", "user.name", "Ada Voss"); err != nil {
		return err
	}
	if err := b.git("config", "user.email", "ada@voss.example"); err != nil {
		return err
	}
	for k, v := range map[string]string{
		"commit.gpgsign": "false",
		"tag.gpgSign":    "false",
		"core.fsync":     "none",
		"gc.auto":        "0",
	} {
		if err := b.git("config", k, v); err != nil {
			return err
		}
	}

	b.files["README.md"] = []string{
		"# gitstrata",
		"",
		"A geological section through the history of a repository.",
		"",
		"## Running",
		"",
		"    gitstrata . --svg section.svg",
		"",
		"The demo is synthetic and generated from a fixed seed.",
	}
	b.files["cmd/gitstrata/main.go"] = lines("go", "main", 34)
	b.files["internal/strata/strata.go"] = lines("go", "strata", 260)
	b.files["internal/strata/render.go"] = lines("go", "render", 120)
	b.files["internal/strata/period.go"] = lines("go", "period", 96)
	b.files["internal/strata/ownership.go"] = lines("go", "ownership", 140)
	b.files["internal/demo/generate.go"] = lines("go", "generate", 70)
	b.files["web/index.js"] = lines("js", "web", 84)
	b.files["web/style.css"] = lines("css", "section", 52)
	b.files["scripts/analyze.py"] = lines("py", "analyze", 76)
	b.files["tools/check.rs"] = lines("rs", "check", 54)
	b.files["docs/field notes.md"] = lines("md", "field", 24)
	b.files["docs/carte géologique.md"] = lines("md", "carte", 18)
	if err := b.commit("initial survey"); err != nil {
		return err
	}

	tags := map[int]string{18: "v0.1", 96: "v0.5", 176: "v1.0", 288: "v2.0"}
	rewriteAt := commits / 2
	for i := 1; i < commits; i++ {
		b.index = i
		if i == 28 {
			if err := b.rename("web/index.js", "web/app.js", "move web entry point"); err != nil {
				return err
			}
		} else if i == rewriteAt {
			if err := b.rewrite(); err != nil {
				return err
			}
		} else {
			if err := b.stepRandom(); err != nil {
				return err
			}
		}
		if name, ok := tags[i]; ok {
			if err := b.git("tag", name); err != nil {
				return err
			}
		}
	}
	return nil
}

func (b *builder) date() string {
	// A little clock jitter keeps the deposits from looking mechanical.
	jitter := time.Duration(b.rng.Intn(5)-2) * time.Hour
	return b.start.Add(time.Duration(b.index) * b.step).Add(jitter).Format(time.RFC3339)
}

func (b *builder) env() []string {
	a := authors[b.index%len(authors)]
	d := b.date()
	return append(os.Environ(),
		"GIT_AUTHOR_NAME="+a.name, "GIT_AUTHOR_EMAIL="+a.email,
		"GIT_COMMITTER_NAME="+a.name, "GIT_COMMITTER_EMAIL="+a.email,
		"GIT_AUTHOR_DATE="+d, "GIT_COMMITTER_DATE="+d,
		"GIT_OPTIONAL_LOCKS=0", "LC_ALL=C",
	)
}

func (b *builder) git(args ...string) error {
	cmd := exec.Command("git", append([]string{"-C", b.dir}, args...)...)
	cmd.Env = b.env()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git %v: %v: %s", args, err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func (b *builder) writeAll() error {
	for p, content := range b.files {
		full := filepath.Join(b.dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return err
		}
		text := strings.Join(content, "\n")
		if len(content) > 0 {
			text += "\n"
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func (b *builder) commit(message string) error {
	// Avoid empty commits by ensuring something changed.
	if err := b.writeAll(); err != nil {
		return err
	}
	if err := b.git("add", "-A"); err != nil {
		return err
	}
	if err := b.git("commit", "-q", "--allow-empty", "-m", message); err != nil {
		return err
	}
	return nil
}

func (b *builder) paths() []string {
	out := make([]string, 0, len(b.files))
	for p := range b.files {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

func (b *builder) choose() string {
	paths := b.paths()
	if len(paths) == 0 {
		return ""
	}
	// Favour source files but keep documentation in the mix.
	for tries := 0; tries < 8; tries++ {
		p := paths[b.rng.Intn(len(paths))]
		if !strings.HasPrefix(p, "docs/") || b.rng.Intn(3) == 0 {
			return p
		}
	}
	return paths[b.rng.Intn(len(paths))]
}

func (b *builder) stepRandom() error {
	switch n := b.rng.Intn(100); {
	case n < 46:
		p := b.choose()
		base := len(b.files[p])
		b.files[p] = append(b.files[p], lines(extLang(p), fmt.Sprintf("%s_%d", stem(p), b.index), 2+b.rng.Intn(15))...)
		_ = base
		return b.commit(fmt.Sprintf("deposit in %s", p))
	case n < 62:
		p := b.choose()
		if len(b.files[p]) == 0 {
			return b.stepRandom()
		}
		idx := b.rng.Intn(len(b.files[p]))
		b.files[p][idx] = fmt.Sprintf("%s_line_%d_%d", stem(p), b.index, b.rng.Intn(999))
		return b.commit(fmt.Sprintf("revise %s", p))
	case n < 76:
		p := b.choose()
		if len(b.files[p]) < 4 {
			return b.stepRandom()
		}
		start := b.rng.Intn(len(b.files[p]) - 2)
		count := 1 + b.rng.Intn(len(b.files[p])-start-1)
		b.files[p] = append(b.files[p][:start], b.files[p][start+count:]...)
		return b.commit(fmt.Sprintf("erode %s", p))
	case n < 88:
		p := fmt.Sprintf("internal/%s/part_%03d.go", []string{"strata", "render", "survey", "field"}[b.rng.Intn(4)], b.index)
		b.files[p] = lines("go", fmt.Sprintf("part_%d", b.index), 8+b.rng.Intn(30))
		return b.commit(fmt.Sprintf("open %s", p))
	case n < 94:
		paths := b.paths()
		if len(paths) < 9 {
			return b.stepRandom()
		}
		p := paths[b.rng.Intn(len(paths))]
		delete(b.files, p)
		_ = os.Remove(filepath.Join(b.dir, filepath.FromSlash(p)))
		return b.commit(fmt.Sprintf("abandon %s", p))
	default:
		p := b.choose()
		newp := fmt.Sprintf("moved/%03d_%s", b.index, filepath.Base(p))
		b.files[newp] = b.files[p]
		delete(b.files, p)
		full := filepath.Join(b.dir, filepath.FromSlash(p))
		newFull := filepath.Join(b.dir, filepath.FromSlash(newp))
		_ = os.MkdirAll(filepath.Dir(newFull), 0o755)
		if err := os.Rename(full, newFull); err != nil {
			return err
		}
		return b.commit(fmt.Sprintf("move %s", p))
	}
}

func (b *builder) rename(old, new, message string) error {
	content := b.files[old]
	delete(b.files, old)
	b.files[new] = content
	full := filepath.Join(b.dir, filepath.FromSlash(old))
	newFull := filepath.Join(b.dir, filepath.FromSlash(new))
	if err := os.MkdirAll(filepath.Dir(newFull), 0o755); err != nil {
		return err
	}
	if err := os.Rename(full, newFull); err != nil {
		return err
	}
	return b.commit(message)
}

func (b *builder) rewrite() error {
	// A deliberate architectural replacement: remove the aging core and lay
	// down a smaller set of focused modules. This produces a clear unconformity.
	delete(b.files, "internal/strata/strata.go")
	_ = os.Remove(filepath.Join(b.dir, "internal/strata/strata.go"))
	b.files["internal/strata/core.go"] = lines("go", "core", 70)
	b.files["internal/strata/run.go"] = lines("go", "run", 62)
	b.files["internal/strata/layers.go"] = lines("go", "layers", 58)
	b.files["internal/strata/palette.go"] = lines("go", "palette", 44)
	b.files["internal/strata/erase.go"] = lines("go", "erase", 38)
	return b.commit("rebuild the strata module")
}

func stem(p string) string {
	base := filepath.Base(p)
	if i := strings.LastIndexByte(base, '.'); i > 0 {
		return base[:i]
	}
	return base
}

func extLang(p string) string {
	switch filepath.Ext(p) {
	case ".go":
		return "go"
	case ".py":
		return "py"
	case ".js":
		return "js"
	case ".css":
		return "css"
	case ".rs":
		return "rs"
	case ".md":
		return "md"
	case ".sh":
		return "sh"
	default:
		return "go"
	}
}

func lines(lang, base string, n int) []string {
	out := make([]string, n)
	for i := range out {
		switch lang {
		case "go":
			out[i] = fmt.Sprintf("\tvalue_%s_%d := measure(%d, %d)", sanitize(base), i, i, i*7)
		case "py":
			out[i] = fmt.Sprintf("def %s_%d(sample): return sample * %d", sanitize(base), i, i+1)
		case "js":
			out[i] = fmt.Sprintf("const %s%d = (x) => x * %d + offset;", sanitize(base), i, i)
		case "css":
			out[i] = fmt.Sprintf(".%s-%d { margin: %dpx; color: #%02x%02x%02x; }", sanitize(base), i, i%9, (i*37)%200, (i*61)%200, (i*83)%200)
		case "rs":
			out[i] = fmt.Sprintf("pub fn %s_%d(v: i64) -> i64 { v * %d }", sanitize(base), i, i+1)
		case "sh":
			out[i] = fmt.Sprintf("measure %s %d", sanitize(base), i)
		case "md":
			if i%4 == 0 {
				out[i] = fmt.Sprintf("## Note %d", i)
			} else {
				out[i] = fmt.Sprintf("A field observation numbered %d, recorded in the section notebook.", i)
			}
		default:
			out[i] = fmt.Sprintf("line_%s_%d", sanitize(base), i)
		}
	}
	return out
}

func sanitize(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}
