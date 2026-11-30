# gitstrata

gitstrata draws a git repository's first-parent history as a geological cross-section: each stratum is the code written in one calendar period, and later deletions erode it.

![A geological cross-section of a synthetic repository](docs/hero.png)

> Built by DeepSeek V4.1 Flash, directed and reviewed by Claude Opus 5.5, published as an experiment.

## What it does

- Computes, for every period, how many lines written in that period survive at every later commit.
- Supports `--by period|lang|dir|author`, with mailmap-aware author names and `--anonymize`.
- Reconstructs line ownership exactly from first-parent diffs. It does not run `git blame` per period.
- Writes a terminal cross-section, a survey-sheet SVG, a self-contained interactive HTML viewer, and JSON.
- Reports a Kaplan-Meier half-life with right censoring, the oldest surviving line, the largest erosion event, tags and notable commits.
- Handles merges, renames, binary files, symlinks, submodules, quoted and non-ASCII paths, empty repositories and shallow clones.
- Uses only the Go standard library. A `git` binary is required.

The demo section above is a synthetic repository with 360 commits, four invented authors, 41 files, 71 monthly layers, 4,145 deposited lines and 1,853 surviving lines. Its measured Kaplan-Meier half-life is 2.9 years. The generator is deterministic from a seed.

## How it works

The analyser first reads commit metadata, then walks first-parent history once with unified diffs, maintaining line ownership as run-length encoded intervals per file.

1. **Commit metadata.** `git log --first-parent --reverse` supplies hashes, mailmapped authors, committer times and parents. The auto interval picks week, month, quarter or year so the section has roughly 40 to 120 layers.
2. **One patch stream.** A second pass runs `git log --first-parent --reverse -p -U0 -M --diff-merges=first-parent`. No content is stored. Each hunk is reduced to an old line range, an old count and a new count.
3. **Ownership edits.** For each file, a `lineage.Rope` holds runs of `(owner, count)`. Each run's owner is the commit that introduced those lines. A hunk removes old runs and inserts one run owned by the current commit. A rename moves the rope. Binary, symlink and submodule changes are discarded.
4. **Survivorship.** Layer counts are updated incrementally as lines are added and removed, so no full recount is needed per commit. A snapshot of every layer's count is recorded after each commit.
5. **Statistics.** Every removed line contributes an observed lifetime. Every line alive at HEAD contributes a right-censored lifetime. The product-limit (Kaplan-Meier) estimator gives the survival curve; the reported half-life is the first event time at which survival reaches 0.5. If it never does, the result is a censored lower bound.
6. **Rendering.** The same snapshot matrix feeds the terminal, SVG, HTML and JSON writers. The final per-file scan for censoring and the oldest line uses a bounded worker pool; diff application stays sequential because ownership depends on commit order.

The run-length ownership structure is tested against a naive slice model under random edits. Integration tests create random repositories with real git commits, renames and merges, then compare every surviving line's owner with `git blame --first-parent`. That comparison is the exactness test; blame is not used by the analyser.

## Install and run

A recent Go toolchain and git are required. The analyser passes `--diff-merges=first-parent`, which is available in Git 2.31 and later.

```sh
go install github.com/VideoGameOutlaw/gitstrata@latest   # or: go build -o gitstrata .
./gitstrata                 # current directory
./gitstrata ../my-repo
./gitstrata . --by author --interval quarter
./gitstrata . --since 2023-01 --svg section.svg --html section.html
```

Options may appear before or after the repository path.

| Flag | Meaning |
| --- | --- |
| `--by period\|lang\|dir\|author` | What the strata represent. Default `period`. |
| `--since YYYY[-MM[-DD]]` | Start the displayed section at this date. Earlier surviving lines form a `Basement` layer in period mode. |
| `--interval auto\|week\|month\|quarter\|year` | Calendar bucket size. Default `auto`. |
| `--svg PATH` | Write a 1440x900 SVG survey sheet. |
| `--html PATH` | Write a self-contained interactive HTML file. |
| `--json` | Write JSON to stdout instead of the terminal view. |
| `--theme field\|ink\|night` | Colour scheme. Default `field`. |
| `--width N` | Terminal width in columns. Defaults to `COLUMNS`, then 100. |
| `--exclude GLOB` | Ignore matching paths. Repeatable. Supports `*`, `?`, `**` and character classes. |
| `--anonymize` | Replace author names with `Author 1`, `Author 2`, and so on. |
| `--no-color` | Disable ANSI colour; the terminal view uses a distinct glyph per layer. |
| `--verbose` | Print phase timings to stderr. |
| `--version` | Print the version. |

Examples:

```sh
./gitstrata . --by lang --theme night --svg strata-by-language.svg
./gitstrata /path/to/clone --by author --anonymize --json > authors.json
./gitstrata . --exclude 'vendor/**' --exclude '*.min.js' --svg filtered.svg
```

## Outputs

**Terminal.** Truecolor half blocks with per-lithology shading, a year legend and the survival statistics. `--no-color` switches to a distinct glyph per layer and a glyph legend, and is covered by a golden test.

![Terminal view of the synthetic demo](docs/terminal.png)

**SVG.** A survey sheet with six hand-drawn lithology patterns (limestone brick, sandstone stipple, shale dashes, gravel, coal and marl), hairline contacts, wavy erosion surfaces, unconformity markers, fossils at tags and notable commits, a measured section at HEAD, age ticks, a scale bar, a legend and a title block. `docs/night.svg` is the night theme.

**HTML.** One file with no external requests. It opens on the section, supports pointer and keyboard readings, isolates a layer from the select or by clicking a stratum, replays the deposit with a growth clip, and stores the isolated layer in `#layer=N`. The hash is validated and clamped on load. With `prefers-reduced-motion` the replay is instant. On screens under 900 px the sheet pans horizontally instead of shrinking into illegibility.

**JSON.** Repository metadata, options, periods, decorated layers, every commit, every snapshot with per-layer counts, tags, unconformities and the survival statistics. The schema is defined by `internal/render/json.go`.

## Build, test, verify

```sh
gofmt -l .
go vet ./...
go test ./...
go build ./...
```

If a sandbox makes the Go build cache unwritable, put it under the temporary directory:

```sh
GOCACHE="$TMPDIR/go-cache" GOPATH="$TMPDIR/go" GOFLAGS=-mod=mod go test ./...
```

The test suite includes:

- run-length ownership against a naive slice model under random edits;
- the unified-diff parser, including quoted paths, renames, binary files, submodules and symlinks;
- the glob matcher;
- the Kaplan-Meier estimator against a hand-computed example;
- SVG well-formedness through `encoding/xml`;
- a golden terminal render;
- interval selection, language mapping, mailmap and anonymisation;
- empty repositories and shallow clones;
- integration tests that build random repositories with real git and compare every line with `git blame --first-parent`.

Browser checks are optional because Playwright is not a runtime dependency. Install it outside the repository and point the scripts at it:

```sh
npm install --prefix "$TMPDIR/gitstrata-pw" @playwright/test@1.65.0
export PLAYWRIGHT_DIR="$TMPDIR/gitstrata-pw/node_modules"
export PLAYWRIGHT_MODULE="$PLAYWRIGHT_DIR/playwright/index.mjs"

./gitstrata . --html /tmp/section.html
node scripts/browser-check.mjs /tmp/section.html
```

`scripts/browser-check.mjs` verifies console cleanliness, no external requests, hover, isolation, replay, keyboard access, hash handling, reduced motion and the 360/390 px layouts.

## Regenerate the demo images

The demo repository is synthetic. It is generated by `internal/demo` using real git commits over six invented years, with four invented authors, several languages, a rename and a deliberate large rewrite. A full run takes a few minutes because it creates every commit with the git binary.

```sh
export PLAYWRIGHT_DIR="$TMPDIR/gitstrata-pw/node_modules"
scripts/gen-docs.sh          # writes docs/*.svg and docs/*.png
```

Useful overrides for a quicker check: `GS_COMMITS=60 GS_DOCS=/tmp/gitstrata-docs scripts/gen-docs.sh`.

The generated images are `docs/hero.svg`, `docs/hero.png`, `docs/night.svg`, `docs/night.png`, `docs/terminal.svg`, `docs/terminal.png`, `docs/interactive.png` and `docs/mobile.png`.

## Limitations

- History is first-parent only. Side-branch commits are folded into the merge commit where they enter the first-parent chain. This is deliberate and is what makes the result comparable to `git blame --first-parent`.
- Lines are the unit. Reformatting, re-indentation and reflowing count as change. The analyser does not parse languages.
- Renames are detected by git's `-M` similarity threshold. Copies are not tracked, and a low-similarity move becomes a deletion plus an addition.
- Binary file contents, symlinks and submodule contents are not analysed. A text file that becomes binary loses its tracked lines.
- In a shallow clone, the shallow boundary is treated as the origin of history. Lines older than the available history are unknown.
- Excluded paths are not tracked while they match. Moving a file out of an excluded path does not recover ownership from before it was excluded.
- `--since` changes the displayed range but the full first-parent history is still walked to establish exact ownership. Pre-since lines are folded into a `Basement` layer in period mode.
- Kaplan-Meier is descriptive. Lines are not independent observations and a repository is not a controlled experiment. Censored results are reported as lower bounds.
- The SVG and HTML sample at most 360 commits for drawing, while preserving tag and unconformity positions. JSON contains every snapshot.
- Memory grows with commits multiplied by layers because one counts slice is retained per commit. The patch stream itself is not buffered.
- The terminal legend groups periods by year. Use the SVG, HTML or JSON for individual period detail.
- The interactive HTML embeds its data; the demo file is about 1.7 MB.

## License

MIT. Copyright (c) 2026 VideoGameOutlaw.
