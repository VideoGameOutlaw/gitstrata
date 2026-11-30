# gitstrata

gitstrata draws a git repository's first-parent history as a geological cross-section: each stratum is the code written in one calendar period, and later deletions erode it.

![A geological cross-section of a synthetic repository](docs/hero.png)

> Built by DeepSeek V4.1 Flash and Claude Opus 5.5, published as an experiment.

## What it does

- Computes, for every period, how many lines written in that period survive at every later commit.
- Supports `--by period|lang|dir|author`, with mailmap-aware author names and `--anonymize`.
- Reconstructs line ownership from first-parent diffs and is tested line by line against `git blame --first-parent`. It does not run blame itself.
- Runs the diffs in parallel and gives the same result for any number of workers, any git configuration, and a bare or checked-out repository.
- Writes a terminal cross-section, a survey-sheet SVG, a self-contained interactive HTML viewer, and JSON.
- Reports a Kaplan-Meier half-life with right censoring, the oldest surviving line, the largest erosion event, tags and notable commits.
- Handles octopus and evil merges, renames, files that change between text, binary, symlink and submodule, paths that are not UTF-8, wrong clocks, replace refs and grafts, worktrees, SHA-256 repositories, empty repositories and shallow clones.
- Uses only the Go standard library. A `git` binary is required.

The demo section above is a synthetic repository with 360 commits, four invented authors, 48 files, 71 monthly layers, 3,956 deposited lines and 1,692 surviving lines. Its measured Kaplan-Meier half-life is 2.7 years. The generator is deterministic from a seed.

## How it works

1. **Commit metadata.** `git rev-list --first-parent --reverse` supplies hashes, mailmapped authors, committer dates and parents. The auto interval picks week, month, quarter or year so the section has roughly 40 to 120 layers.
2. **Dates.** First-parent order is topological, but clocks can be wrong. The longest non-decreasing subsequence of the committer dates is kept, which changes the fewest dates; every other commit takes the date of the kept commit before it. The number of changed dates is printed, and JSON keeps the recorded ones.
3. **Parallel diffs.** A diff depends only on two trees, so up to eight workers each take small chunks of consecutive commits. A worker feeds `commit parent` lines to two long-running `git diff-tree --stdin` processes. One prints zero-context patches for modified, renamed and type-changed files (`-p -U0 -M50%`), the other lists created and deleted paths without diffing them. Created files only need a line count, which comes from `git cat-file --batch` and is cached by object id. Every option that configuration or the environment could change is fixed on the command line, and attributes are read from the empty tree. Hunk headers are kept; content is skipped in the read buffer.
4. **Ownership edits.** The chunks are applied in commit order. For each file, a `lineage.Rope` holds runs of `(owner, count)`, where an owner is the commit that introduced the lines. A hunk removes old runs and inserts one run owned by the current commit. A rename moves the rope. Excluded files are followed without being counted, so a file that leaves an excluded directory keeps its ownership.
5. **Survivorship.** Layer counts are updated as lines are added and removed. Each snapshot stores only the layers that changed.
6. **Statistics.** Every removed line contributes an observed lifetime. Every line alive at HEAD contributes a right-censored lifetime. The product-limit (Kaplan-Meier) estimator gives the survival curve; the reported half-life is the first event time at which survival reaches 0.5. If it never does, the result is a censored lower bound.
7. **Rendering.** The same snapshots feed the terminal, SVG, HTML and JSON writers.

The run-length ownership structure is tested against a naive slice model under random edits. Integration tests create random repositories with renames, octopus merges and merges that change lines of their own, then compare every surviving line's owner with `git blame --first-parent`. That comparison is the exactness test; blame is not used by the analyser.

## Install and run

A recent Go toolchain and git are required. Git 2.41 or later is recommended: older versions cannot read attributes from another tree, so paths that `.gitattributes` marks as binary take a slower route to the same result.

```sh
go install github.com/VideoGameOutlaw/gitstrata@latest   # installs gitstrata on your Go bin path
go build -o gitstrata .                                  # or build it in a clone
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
| `--anonymize` | Replace author names with `Author 1`, `Author 2`, and so on, and leave out commit subjects, the branch and the repository path. The repository name, file names and tags stay. |
| `--no-color` | Disable ANSI colour (also off when the output is not a terminal); the terminal view uses a distinct glyph per layer. |
| `--jobs N` | Parallel git workers. Default: the number of CPUs, at most 8. |
| `--verbose` | Print phase timings to stderr. |
| `--version` | Print the version. |

Examples:

```sh
./gitstrata . --by lang --theme night --svg strata-by-language.svg
./gitstrata /path/to/clone --by author --anonymize --json > authors.json
./gitstrata . --exclude 'vendor/**' --exclude '*.min.js' --svg filtered.svg
```

## Outputs

**Terminal.** Truecolor half blocks with per-lithology shading, on the same time axis and vertical scale as the SVG, with a year legend and the survival statistics. `--no-color` switches to one glyph per layer (they repeat after 120), and the legend gives the glyph range of each year.

![Terminal view of the synthetic demo](docs/terminal.png)

**SVG.** A survey sheet with six hand-drawn lithology patterns (limestone brick, sandstone stipple, shale dashes, gravel, coal and marl), hairline contacts, wavy erosion surfaces, unconformity markers, fossils at tags and notable commits, a measured section at HEAD, age ticks, a scale bar, the largest strata, a legend and a title block. The texture of a layer only tells neighbours apart; it carries no data. `docs/night.svg` is the night theme.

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
- the Kaplan-Meier estimator against hand-computed examples;
- SVG well-formedness through `encoding/xml`;
- a golden terminal render;
- interval selection, language mapping, mailmap and anonymisation;
- empty repositories and shallow clones;
- random repositories compared line by line with `git blame --first-parent`, with one worker and with several;
- merge shapes, renames, type and mode changes, binary transitions, line endings, hostile paths, exclude boundaries, wrong dates, replace refs, grafts, worktrees, bare and SHA-256 repositories;
- a user configuration and environment that set every diff, log, colour and attribute option known to interfere;
- git processes that die, or stop early and report success.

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

The demo repository is synthetic. It is generated by `internal/demo` as real git commits over six invented years, with four invented authors, several languages, a rename and a deliberate large rewrite. Its history is written through one `git fast-import`.

```sh
export PLAYWRIGHT_DIR="$TMPDIR/gitstrata-pw/node_modules"
scripts/gen-docs.sh          # writes docs/*.svg and docs/*.png
```

Useful overrides for a quicker check: `GS_COMMITS=60 GS_DOCS=/tmp/gitstrata-docs scripts/gen-docs.sh`.

The generated images are `docs/hero.svg`, `docs/hero.png`, `docs/night.svg`, `docs/night.png`, `docs/terminal.svg`, `docs/terminal.png`, `docs/interactive.png` and `docs/mobile.png`.

## Limitations

- History is first-parent only. Side-branch commits are folded into the merge commit where they enter the first-parent chain. This is deliberate and is what makes the result comparable to `git blame --first-parent`.
- Lines are the unit. Reformatting, re-indentation and reflowing count as change. The analyser does not parse languages.
- Renames are detected by git at 50% similarity. Copies are not tracked, and a low-similarity move becomes a deletion plus an addition. In a commit where created times deleted files exceeds one million (git's limit of 1,000, fixed here) git only pairs identical files and files that keep their name.
- When one deleted file resembles several new ones, git assigns it to one of them. `git blame` searches for each file on its own and can credit more than one.
- A commit whose date contradicts history order is drawn at its predecessor's date, so its lines count in that period.
- Whether a file is text is decided by content alone (a NUL byte in the first 8,000), not by `.gitattributes`. Use `--exclude` for lock files and other generated text.
- Binary file contents, symlinks and submodule contents are not analysed. A text file that becomes binary loses its tracked lines; when it becomes text again, all its lines belong to that commit.
- In a shallow clone, the shallow boundary is treated as the origin of history. Lines older than the available history are unknown.
- Excluding paths does not make the analysis faster.
- `--since` changes the displayed range but the full first-parent history is still walked to establish exact ownership. Pre-since lines are folded into a `Basement` layer in period mode.
- Kaplan-Meier is descriptive. Lines are not independent observations and a repository is not a controlled experiment. Censored results are reported as lower bounds.
- The SVG and HTML draw about 360 commits, plus every marked unconformity and up to 12 tags. Labels that do not fit are left out. JSON contains every snapshot.
- Memory grows with the number of commits, files and layer changes. File content is not kept, and at most 64 commits or so are diffed ahead of the one being applied. Each worker runs three git processes with their own caches.
- Parallel workers cost more CPU time in total, because each git process unpacks its own delta bases. A single commit is never split, so one enormous commit limits the speed.
- The terminal legend groups periods by year. Use the SVG, HTML or JSON for individual period detail.
- The interactive HTML embeds its data; the demo file is about 0.9 MB.

## License

MIT. Copyright (c) 2026 VideoGameOutlaw.
