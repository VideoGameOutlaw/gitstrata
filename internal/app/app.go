// Package app wires command-line parsing to the analyser and renderers.
package app

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/VideoGameOutlaw/gitstrata/internal/analyze"
	"github.com/VideoGameOutlaw/gitstrata/internal/render"
)

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error {
	*s = append(*s, v)
	return nil
}

// Main runs the CLI and returns a process exit code.
func Main(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("gitstrata", flag.ContinueOnError)
	fs.SetOutput(stderr)
	by := fs.String("by", "period", "strata by period, lang, dir or author")
	since := fs.String("since", "", "ignore history before YYYY, YYYY-MM or YYYY-MM-DD")
	interval := fs.String("interval", "auto", "auto, week, month, quarter or year")
	svgOut := fs.String("svg", "", "write an SVG cross-section to this path")
	htmlOut := fs.String("html", "", "write a self-contained interactive HTML file to this path")
	jsonOut := fs.Bool("json", false, "write JSON to stdout instead of the terminal view")
	theme := fs.String("theme", "field", "field, ink or night")
	width := fs.Int("width", 0, "terminal width in columns (default auto)")
	noColor := fs.Bool("no-color", false, "disable ANSI colour")
	verbose := fs.Bool("verbose", false, "print timings to stderr")
	anonymize := fs.Bool("anonymize", false, "replace author names with Author N")
	jobs := fs.Int("jobs", 0, "parallel git workers (default: CPUs, at most 8)")
	version := fs.Bool("version", false, "print version")
	var exclude stringList
	fs.Var(&exclude, "exclude", "glob to exclude (repeatable)")

	fs.Usage = func() { usage(stderr) }
	if err := fs.Parse(reorderArgs(args)); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if *version {
		fmt.Fprintf(stdout, "gitstrata %s\n", render.Version)
		return 0
	}
	if fs.NArg() > 1 {
		fmt.Fprintln(stderr, "gitstrata: expected at most one repository path")
		return 2
	}
	path := "."
	if fs.NArg() == 1 {
		path = fs.Arg(0)
	}
	switch *theme {
	case "field", "ink", "night":
	default:
		fmt.Fprintf(stderr, "gitstrata: unknown --theme %q (want field, ink or night)\n", *theme)
		return 2
	}
	opts := analyze.Options{
		By:        *by,
		Interval:  *interval,
		Exclude:   exclude,
		Anonymize: *anonymize,
		Jobs:      *jobs,
	}
	if err := opts.Validate(); err != nil {
		fmt.Fprintf(stderr, "gitstrata: %v\n", err)
		return 2
	}
	if *since != "" {
		t, err := analyze.ParseSince(*since)
		if err != nil {
			fmt.Fprintf(stderr, "gitstrata: %v\n", err)
			return 2
		}
		opts.Since = &t
	}
	if *jobs < 0 {
		fmt.Fprintln(stderr, "gitstrata: --jobs cannot be negative")
		return 2
	}
	if *width < 0 {
		fmt.Fprintln(stderr, "gitstrata: --width cannot be negative")
		return 2
	}

	res, err := analyze.Run(path, opts)
	if err != nil {
		fmt.Fprintf(stderr, "gitstrata: %v\n", err)
		return 1
	}
	if n := res.Repo.Redated; n > 0 {
		fmt.Fprintf(stderr, "gitstrata: note: %d of %d commits have committer dates that contradict history order; they were placed at their predecessor's date\n", n, len(res.Commits))
	}
	if *verbose {
		fmt.Fprintf(stderr, "gitstrata: metadata %s · patches %s · finalise %s · %d commits · %d layers\n",
			res.Timings.Metadata.Round(1000), res.Timings.Patches.Round(1000), res.Timings.Finalize.Round(1000),
			len(res.Commits), len(res.Layers))
	}

	if *svgOut != "" {
		svg, err := render.SVG(res, *theme, false)
		if err != nil {
			fmt.Fprintf(stderr, "gitstrata: svg: %v\n", err)
			return 1
		}
		if err := writeFile(*svgOut, []byte(svg)); err != nil {
			fmt.Fprintf(stderr, "gitstrata: %v\n", err)
			return 1
		}
	}
	if *htmlOut != "" {
		html, err := render.HTML(res, *theme)
		if err != nil {
			fmt.Fprintf(stderr, "gitstrata: html: %v\n", err)
			return 1
		}
		if err := writeFile(*htmlOut, []byte(html)); err != nil {
			fmt.Fprintf(stderr, "gitstrata: %v\n", err)
			return 1
		}
	}
	if *jsonOut {
		data, err := render.JSON(res, *theme)
		if err != nil {
			fmt.Fprintf(stderr, "gitstrata: json: %v\n", err)
			return 1
		}
		_, _ = stdout.Write(data)
		_, _ = io.WriteString(stdout, "\n")
		return 0
	}
	w := *width
	if w == 0 {
		w = terminalWidth()
	}
	color := !*noColor
	if f, ok := stdout.(*os.File); ok {
		// Escape sequences do not belong in a pipe or a file.
		if fi, err := f.Stat(); err != nil || fi.Mode()&os.ModeCharDevice == 0 {
			color = false
		}
	}
	if _, ok := os.LookupEnv("NO_COLOR"); ok {
		color = false
	}
	out, err := render.Terminal(res, *theme, w, color)
	if err != nil {
		fmt.Fprintf(stderr, "gitstrata: terminal: %v\n", err)
		return 1
	}
	_, _ = io.WriteString(stdout, out)
	return 0
}

// reorderArgs lets a positional repository path appear before options. The
// standard flag package stops at the first non-flag argument.
func reorderArgs(args []string) []string {
	takesValue := map[string]bool{
		"by": true, "since": true, "interval": true, "svg": true, "html": true,
		"theme": true, "width": true, "exclude": true, "jobs": true,
	}
	var flags, positional []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			flags = append(flags, a)
			name := strings.TrimLeft(a, "-")
			if eq := strings.IndexByte(name, '='); eq >= 0 {
				continue
			}
			if takesValue[name] && i+1 < len(args) {
				flags = append(flags, args[i+1])
				i++
			}
			continue
		}
		positional = append(positional, a)
	}
	// The separator keeps a path that starts with "-" from becoming a flag.
	return append(append(flags, "--"), positional...)
}

func writeFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create %s: %w", dir, err)
		}
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

func terminalWidth() int {
	if s := os.Getenv("COLUMNS"); s != "" {
		if n, err := strconv.Atoi(s); err == nil && n > 0 {
			return n
		}
	}
	return 100
}

func usage(w io.Writer) {
	fmt.Fprint(w, `gitstrata [path] [options]

Draws a git repository's first-parent history as a geological section. Each
stratum is the code deposited in one calendar period; later deletions erode it.

Options:
  --by period|lang|dir|author   what the strata represent (default period)
  --since YYYY[-MM[-DD]]        start the displayed section at this date
  --interval auto|week|month|quarter|year
  --svg PATH                    write an SVG survey sheet
  --html PATH                   write a self-contained interactive viewer
  --json                        write JSON to stdout instead of the terminal view
  --theme field|ink|night       colour scheme (default field)
  --width N                     terminal width in columns
  --exclude GLOB                ignore matching paths (repeatable)
  --anonymize                   replace author names with Author N
  --no-color                    disable ANSI colour
  --jobs N                      parallel git workers (default: CPUs, at most 8)
  --verbose                     print phase timings to stderr
  --version                     print the version
  -h, --help                    show this help

Examples:
  gitstrata
  gitstrata ../my-repo --by author --interval quarter
  gitstrata --since 2023-01 --svg section.svg --html section.html
`)
}
