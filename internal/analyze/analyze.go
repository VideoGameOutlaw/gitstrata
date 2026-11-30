// Package analyze reconstructs line ownership through first-parent history
// and derives the surviving strata used by every output format.
package analyze

import (
	"errors"
	"fmt"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/VideoGameOutlaw/gitstrata/internal/gitlog"
	"github.com/VideoGameOutlaw/gitstrata/internal/lineage"
)

type originKey struct {
	Commit    int
	Lang      string
	Directory string
}

type layerKey struct {
	Kind string
	Key  string
}

type analyzer struct {
	r           *Result
	files       map[string]lineage.Rope
	origins     []Origin
	originIndex map[originKey]int32
	layerIndex  map[layerKey]int

	current  []int32
	deposits []int

	total       int
	events      map[int64]int
	matcher     *Matcher
	baseID      int
	periodLayer []int

	displayStart int
	curCommit    int
	curTime      time.Time
	curAdded     int
	curDeleted   int
	curBefore    int
}

// Run analyses the repository at path.
func Run(path string, opts Options) (*Result, error) {
	if err := opts.Validate(); err != nil {
		return nil, err
	}
	matcher, err := CompileMatcher(opts.Exclude)
	if err != nil {
		return nil, err
	}
	repo, root, err := resolveRepo(path)
	if err != nil {
		return nil, err
	}

	metaStart := time.Now()
	commits, err := readCommitMetadata(root)
	if err != nil {
		return nil, err
	}
	if len(commits) == 0 {
		return nil, errors.New("repository has no commits")
	}
	metaDur := time.Since(metaStart)

	repo.CommitCount = len(commits)
	repo.FirstTime = commits[0].Time
	for i := range commits {
		commits[i].Index = i
		commits[i].IsMerge = commits[i].Parents > 1
		commits[i].Unconformity = -1
		if commits[i].Time.After(repo.LastTime) {
			repo.LastTime = commits[i].Time
		}
	}
	if opts.Anonymize {
		anonymize(commits)
	}

	displayStart := 0
	if opts.Since != nil {
		for displayStart < len(commits) && commits[displayStart].Time.Before(*opts.Since) {
			displayStart++
		}
		if displayStart >= len(commits) {
			return nil, fmt.Errorf("no commits on or after %s", opts.Since.Format("2006-01-02"))
		}
	}

	interval := opts.Interval
	firstDisplay := commits[displayStart].Time
	if opts.Since != nil && opts.Since.After(firstDisplay) {
		firstDisplay = *opts.Since
	}
	if interval == IntervalAuto {
		interval = ChooseInterval(firstDisplay, repo.LastTime)
	} else if !validInterval(interval) {
		return nil, fmt.Errorf("unknown interval %q", interval)
	}

	periodStarts := Periods(firstDisplay, repo.LastTime, interval)
	periodIndex := make(map[int64]int, len(periodStarts))
	periods := make([]Period, len(periodStarts))
	for i, p := range periodStarts {
		periodIndex[p.Unix()] = i
		periods[i] = Period{Index: i, Start: p, Label: BucketLabel(p, interval)}
	}
	for i := range commits {
		if i < displayStart {
			commits[i].Period = -1
			continue
		}
		b := BucketStart(commits[i].Time, interval)
		idx, ok := periodIndex[b.Unix()]
		if !ok {
			return nil, fmt.Errorf("internal: commit %s fell outside period table", commits[i].Hash[:8])
		}
		commits[i].Period = idx
	}

	res := &Result{
		Repo:         repo,
		Options:      opts,
		Interval:     interval,
		Periods:      periods,
		Commits:      commits,
		DisplayStart: displayStart,
	}
	a := &analyzer{
		r:            res,
		files:        make(map[string]lineage.Rope),
		originIndex:  make(map[originKey]int32),
		layerIndex:   make(map[layerKey]int),
		events:       make(map[int64]int),
		matcher:      matcher,
		baseID:       -1,
		displayStart: displayStart,
	}
	if err := a.initLayers(); err != nil {
		return nil, err
	}

	patchStart := time.Now()
	if err := a.walkPatches(root); err != nil {
		return nil, err
	}
	patchDur := time.Since(patchStart)

	finalStart := time.Now()
	a.finish()
	finalDur := time.Since(finalStart)

	res.Timings = Timings{Metadata: metaDur, Patches: patchDur, Finalize: finalDur}
	res.files = a.files
	res.origins = a.origins
	res.Tags = readTags(root, res.Commits)
	return res, nil
}

// ParseSince accepts a small, explicit set of date formats.
func ParseSince(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, errors.New("empty --since value")
	}
	layouts := []string{
		"2006-01-02",
		"2006-01",
		"2006",
		time.RFC3339,
		"2006-01-02 15:04:05",
	}
	for _, layout := range layouts {
		if t, err := time.ParseInLocation(layout, s, time.UTC); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("cannot parse --since %q (use YYYY, YYYY-MM or YYYY-MM-DD)", s)
}

func readCommitMetadata(root string) ([]Commit, error) {
	st, err := openStream(root,
		"log", "--first-parent", "--reverse", "--no-color",
		"--no-show-signature", "--no-decorate", "--no-notes",
		"--format="+gitlog.CommitFormat,
		"HEAD", "--",
	)
	if err != nil {
		return nil, err
	}
	raw, readErr := gitlog.ReadCommits(st.stdout)
	closeErr := st.Close()
	if readErr != nil {
		return nil, readErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	out := make([]Commit, 0, len(raw))
	for i, c := range raw {
		out = append(out, Commit{
			Index:   i,
			Hash:    c.Hash,
			Time:    c.Time,
			Author:  c.Author,
			Email:   c.Email,
			Subject: c.Subject,
			Parents: len(c.Parents),
		})
	}
	return out, nil
}

func anonymize(commits []Commit) {
	order := make(map[string]int)
	next := 1
	for i := range commits {
		name := commits[i].Author
		if name == "" {
			name = "(unknown)"
		}
		id, ok := order[name]
		if !ok {
			id = next
			next++
			order[name] = id
		}
		commits[i].Author = fmt.Sprintf("Author %d", id)
		commits[i].Email = ""
	}
}

func (a *analyzer) initLayers() error {
	if a.r.Options.By != "period" {
		return nil
	}
	if a.r.Options.Since != nil {
		a.baseID = 0
		a.r.Layers = append(a.r.Layers, Layer{
			ID:        0,
			Key:       "pre",
			Label:     "Basement",
			Kind:      "basement",
			FirstTime: *a.r.Options.Since,
		})
	}
	a.periodLayer = make([]int, len(a.r.Periods))
	for i, p := range a.r.Periods {
		id := len(a.r.Layers)
		a.periodLayer[i] = id
		a.r.Layers = append(a.r.Layers, Layer{
			ID:        id,
			Key:       strconv.Itoa(i),
			Label:     p.Label,
			Kind:      "period",
			FirstTime: p.Start,
		})
	}
	a.current = make([]int32, len(a.r.Layers))
	a.deposits = make([]int, len(a.r.Layers))
	return nil
}

func (a *analyzer) walkPatches(root string) error {
	st, err := openStream(root,
		"log", "--first-parent", "--reverse", "--no-color",
		"--no-show-signature", "--no-decorate", "--no-notes",
		"--no-ext-diff", "--no-textconv",
		"--src-prefix=a/", "--dst-prefix=b/", "--diff-algorithm=myers",
		"--format="+gitlog.CommitFormat,
		"-p", "-U0", "-M", "--diff-merges=first-parent",
		"HEAD", "--",
	)
	if err != nil {
		return err
	}
	idx := 0
	walkErr := gitlog.Walk(st.stdout, func(c gitlog.Commit, files []gitlog.FileChange) error {
		if idx >= len(a.r.Commits) {
			return errors.New("patch stream has more commits than metadata pass")
		}
		want := a.r.Commits[idx]
		if c.Hash != want.Hash {
			return fmt.Errorf("commit order mismatch at %d: got %s want %s", idx, shortHash(c.Hash), shortHash(want.Hash))
		}
		a.beginCommit(idx)
		for _, f := range files {
			if err := a.applyFile(idx, f); err != nil {
				return err
			}
		}
		a.endCommit(idx)
		idx++
		return nil
	})
	closeErr := st.Close()
	if walkErr != nil {
		return walkErr
	}
	if closeErr != nil {
		return closeErr
	}
	if idx != len(a.r.Commits) {
		return fmt.Errorf("patch stream ended after %d of %d commits", idx, len(a.r.Commits))
	}
	return nil
}

func (a *analyzer) beginCommit(ci int) {
	a.curCommit = ci
	a.curTime = a.r.Commits[ci].Time
	a.curAdded, a.curDeleted = 0, 0
	a.curBefore = a.total
}

func (a *analyzer) endCommit(ci int) {
	c := &a.r.Commits[ci]
	c.Added = a.curAdded
	c.Deleted = a.curDeleted
	c.Before = a.curBefore
	c.After = a.total
	if ci >= a.displayStart {
		counts := append([]int32(nil), a.current...)
		a.r.Snapshots = append(a.r.Snapshots, Snapshot{
			CommitIndex: ci,
			Hash:        c.Hash,
			Time:        c.Time,
			Counts:      counts,
			Total:       a.total,
		})
	}
}

func (a *analyzer) applyFile(ci int, f gitlog.FileChange) error {
	text := !f.Binary && !f.Submodule && !f.Symlink
	oldPath, newPath := f.OldPath, f.NewPath
	oldIncluded := oldPath != "" && !a.matcher.Match(oldPath)
	newIncluded := newPath != "" && !a.matcher.Match(newPath)

	if !text {
		if oldIncluded {
			a.dropFile(oldPath)
		}
		return nil
	}
	if !oldIncluded && !newIncluded {
		return nil
	}
	if oldIncluded && !newIncluded {
		a.dropFile(oldPath)
		return nil
	}
	if !oldIncluded && newIncluded {
		if !editsFitEmpty(f.Edits) {
			return nil
		}
		return a.replaceFile(ci, "", newPath, nil, f.Edits)
	}

	oldRope, exists := a.files[oldPath]
	if f.OldPath == "" {
		if exists {
			a.dropFile(oldPath)
		}
		oldRope, exists = nil, false
	}
	if !exists {
		if !editsFitEmpty(f.Edits) {
			return nil
		}
		oldRope = nil
	}
	return a.replaceFile(ci, oldPath, newPath, oldRope, f.Edits)
}

func editsFitEmpty(edits []lineage.Edit) bool {
	for _, e := range edits {
		if e.OldIndex != 0 || e.OldCount != 0 {
			return false
		}
	}
	return true
}

func (a *analyzer) replaceFile(ci int, oldPath, newPath string, oldRope lineage.Rope, edits []lineage.Edit) error {
	added := 0
	for _, e := range edits {
		added += e.NewCount
	}
	owner := int32(0)
	if added > 0 {
		owner = a.internOrigin(ci, newPath)
	}
	newRope, removed, err := oldRope.Apply(edits, owner)
	if err != nil {
		return fmt.Errorf("%s at %s: %w", newPath, shortHash(a.r.Commits[ci].Hash), err)
	}
	a.removeRuns(removed)
	if added > 0 {
		a.creditAdditions(owner, added)
	}
	if oldPath != "" && oldPath != newPath {
		delete(a.files, oldPath)
	}
	a.files[newPath] = newRope
	return nil
}

func (a *analyzer) dropFile(path string) {
	rope, ok := a.files[path]
	if !ok {
		return
	}
	a.removeRuns(rope)
	delete(a.files, path)
}

func (a *analyzer) removeRuns(removed lineage.Rope) {
	for _, run := range removed {
		o := a.origins[run.Owner]
		layer := o.Layer
		a.current[layer] -= run.N
		a.total -= int(run.N)
		a.curDeleted += int(run.N)
		d := a.curTime.Sub(a.r.Commits[o.Commit].Time)
		if d < 0 {
			d = 0
		}
		a.events[int64(d/time.Second)] += int(run.N)
	}
}

func (a *analyzer) creditAdditions(owner int32, n int) {
	o := &a.origins[owner]
	layer := o.Layer
	a.current[layer] += int32(n)
	a.deposits[layer] += n
	a.total += n
	a.curAdded += n
}

func (a *analyzer) internOrigin(ci int, path string) int32 {
	lang := LanguageFor(path)
	dir := DirectoryFor(path)
	key := originKey{Commit: ci, Lang: lang, Directory: dir}
	if id, ok := a.originIndex[key]; ok {
		return id
	}
	layer := a.layerFor(ci, lang, dir)
	id := int32(len(a.origins))
	a.origins = append(a.origins, Origin{Commit: ci, Lang: lang, Dir: dir, Layer: layer})
	a.originIndex[key] = id
	if a.r.Layers[layer].FirstTime.IsZero() && !a.curTime.IsZero() {
		a.r.Layers[layer].FirstTime = a.curTime
	}
	return id
}

func (a *analyzer) layerFor(ci int, lang, dir string) int {
	if a.r.Options.By == "period" {
		p := a.r.Commits[ci].Period
		if p < 0 {
			return a.baseID
		}
		return a.periodLayer[p]
	}
	var key, label string
	switch a.r.Options.By {
	case "author":
		key = a.r.Commits[ci].Author
		label = key
	case "lang":
		key, label = lang, lang
	case "dir":
		key = dir
		label = strings.TrimSuffix(dir, "/")
		if label == "." {
			label = "(root)"
		}
	}
	if key == "" {
		key = "(unknown)"
		label = key
	}
	lk := layerKey{Kind: a.r.Options.By, Key: key}
	if id, ok := a.layerIndex[lk]; ok {
		return id
	}
	id := len(a.r.Layers)
	a.r.Layers = append(a.r.Layers, Layer{
		ID:        id,
		Key:       key,
		Label:     label,
		Kind:      a.r.Options.By,
		FirstTime: a.curTime,
	})
	a.layerIndex[lk] = id
	a.current = append(a.current, 0)
	a.deposits = append(a.deposits, 0)
	for i := range a.r.Snapshots {
		a.r.Snapshots[i].Counts = append(a.r.Snapshots[i].Counts, 0)
	}
	return id
}

type finalFile struct {
	path     string
	censored map[int64]int
	oldest   *OldestLine
}

func (a *analyzer) finish() {
	headTime := a.r.Repo.LastTime
	censored := make(map[int64]int)
	var oldest *OldestLine

	paths := make([]string, 0, len(a.files))
	for path := range a.files {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	results := make([]finalFile, len(paths))
	workers := runtime.NumCPU()
	if workers > 8 {
		workers = 8
	}
	if workers > len(paths) {
		workers = len(paths)
	}
	if workers < 1 {
		workers = 1
	}
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	for i, path := range paths {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, path string) {
			defer wg.Done()
			defer func() { <-sem }()
			results[i] = a.finalizeFile(path, headTime)
		}(i, path)
	}
	wg.Wait()
	for _, res := range results {
		for d, n := range res.censored {
			censored[d] += n
		}
		if earlier(res.oldest, oldest) {
			oldest = res.oldest
		}
	}

	for i := range a.r.Layers {
		a.r.Layers[i].TotalDeposit = a.deposits[i]
		a.r.Layers[i].TotalSurviving = int(a.current[i])
	}
	a.pruneLayers()

	a.r.Stats.TotalSurviving = a.total
	totalDeposited := 0
	for _, l := range a.r.Layers {
		totalDeposited += l.TotalDeposit
	}
	a.r.Stats.TotalDeposited = totalDeposited
	a.r.Stats.HalfLife = KaplanMeier(a.events, censored)
	a.r.Stats.Oldest = oldest

	var biggest *BiggestErosion
	for i := range a.r.Commits {
		c := a.r.Commits[i]
		if c.Deleted <= 0 {
			continue
		}
		if biggest == nil || c.Deleted > biggest.Deleted {
			biggest = &BiggestErosion{
				CommitIndex: i,
				Hash:        c.Hash,
				Time:        c.Time,
				Deleted:     c.Deleted,
				Before:      c.Before,
				After:       c.After,
				Subject:     c.Subject,
			}
		}
	}
	a.r.Stats.BiggestErosion = biggest
	a.r.Unconformities = a.unconformities()
}

func (a *analyzer) finalizeFile(path string, headTime time.Time) finalFile {
	res := finalFile{path: path, censored: make(map[int64]int)}
	line := 1
	for _, run := range a.files[path] {
		o := a.origins[run.Owner]
		ct := a.r.Commits[o.Commit].Time
		d := headTime.Sub(ct)
		if d < 0 {
			d = 0
		}
		res.censored[int64(d/time.Second)] += int(run.N)
		if earlier(&OldestLine{
			Path: path, Line: line, CommitIndex: o.Commit,
			Hash: a.r.Commits[o.Commit].Hash, Time: ct, Author: a.r.Commits[o.Commit].Author,
		}, res.oldest) {
			res.oldest = &OldestLine{
				Path: path, Line: line, CommitIndex: o.Commit,
				Hash: a.r.Commits[o.Commit].Hash, Time: ct, Author: a.r.Commits[o.Commit].Author,
			}
		}
		line += int(run.N)
	}
	return res
}

func earlier(a, b *OldestLine) bool {
	if a == nil {
		return false
	}
	if b == nil {
		return true
	}
	if !a.Time.Equal(b.Time) {
		return a.Time.Before(b.Time)
	}
	if a.Path != b.Path {
		return a.Path < b.Path
	}
	return a.Line < b.Line
}

func (a *analyzer) unconformities() []Unconformity {
	maxBefore := 0
	for _, c := range a.r.Commits {
		if c.Before > maxBefore {
			maxBefore = c.Before
		}
	}
	threshold := maxBefore * 2 / 100
	if threshold < 8 {
		threshold = 8
	}
	var candidates []Unconformity
	for i, c := range a.r.Commits {
		if c.Deleted >= threshold && c.Deleted > 0 {
			candidates = append(candidates, Unconformity{
				CommitIndex: i,
				Hash:        c.Hash,
				Time:        c.Time,
				Deleted:     c.Deleted,
				Before:      c.Before,
				After:       c.After,
				Subject:     c.Subject,
			})
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].Deleted != candidates[j].Deleted {
			return candidates[i].Deleted > candidates[j].Deleted
		}
		return candidates[i].CommitIndex < candidates[j].CommitIndex
	})
	if len(candidates) > 8 {
		candidates = candidates[:8]
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return candidates[i].CommitIndex < candidates[j].CommitIndex
	})
	for i := range candidates {
		candidates[i].Index = i
		if ci := candidates[i].CommitIndex; ci >= 0 && ci < len(a.r.Commits) {
			a.r.Commits[ci].Unconformity = i
		}
	}
	return candidates
}

func (a *analyzer) pruneLayers() {
	keep := make([]int, 0, len(a.r.Layers))
	remap := make([]int, len(a.r.Layers))
	for i := range remap {
		remap[i] = -1
	}
	for i, l := range a.r.Layers {
		if l.TotalDeposit > 0 {
			remap[i] = len(keep)
			keep = append(keep, i)
		}
	}
	if len(keep) == len(a.r.Layers) {
		return
	}
	newLayers := make([]Layer, len(keep))
	for newID, oldID := range keep {
		l := a.r.Layers[oldID]
		l.ID = newID
		newLayers[newID] = l
	}
	for i := range a.r.Snapshots {
		old := a.r.Snapshots[i].Counts
		next := make([]int32, len(keep))
		for oldID, v := range old {
			if oldID < len(remap) && remap[oldID] >= 0 {
				next[remap[oldID]] = v
			}
		}
		a.r.Snapshots[i].Counts = next
	}
	for i := range a.origins {
		if a.origins[i].Layer >= 0 && a.origins[i].Layer < len(remap) {
			a.origins[i].Layer = remap[a.origins[i].Layer]
		}
	}
	a.r.Layers = newLayers
}

func shortHash(h string) string {
	if len(h) > 8 {
		return h[:8]
	}
	return h
}
