// Package analyze reconstructs line ownership through first-parent history
// and derives the surviving strata used by every output format.
package analyze

import (
	"errors"
	"fmt"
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

// tracked is one text file of the model. Excluded files are followed too, so
// that moving one out of the excluded set keeps its line ownership, but their
// lines are not counted.
type tracked struct {
	rope     lineage.Rope
	included bool
}

type layerKey struct {
	Kind string
	Key  string
}

type analyzer struct {
	r           *Result
	files       map[string]*tracked
	origins     []Origin
	originIndex map[originKey]int32
	layerIndex  map[layerKey]int

	current  []int32
	deposits []int
	touched  []int32 // layers changed by the current commit
	before   []int32 // their counts before it, indexed by layer
	isTouch  []bool

	total       int
	events      map[int64]int
	matcher     *Matcher
	baseID      int
	periodLayer []int

	displayStart int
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
	repo, g, err := resolveRepo(path)
	if err != nil {
		return nil, err
	}

	metaStart := time.Now()
	var (
		raw  []gitlog.Commit
		tags string
		wg   sync.WaitGroup
	)
	wg.Add(2)
	go func() { defer wg.Done(); repo.Branch = readBranch(g) }()
	go func() { defer wg.Done(); tags = listTags(g) }()
	raw, err = readCommits(g)
	wg.Wait()
	if err != nil {
		return nil, err
	}
	repo.Head = raw[len(raw)-1].Hash
	g.env = gitEnv("GIT_ATTR_SOURCE=" + emptyTree(repo.Head))
	commits := buildCommits(raw)
	metaDur := time.Since(metaStart)

	repo.CommitCount = len(commits)
	repo.FirstTime = commits[0].Time
	repo.LastTime = commits[len(commits)-1].Time
	for _, c := range commits {
		if c.Redated {
			repo.Redated++
		}
	}
	if opts.Anonymize {
		anonymize(commits)
		repo.Root, repo.Branch = "", ""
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
		files:        make(map[string]*tracked),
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
	if err := a.walk(g, raw); err != nil {
		return nil, err
	}
	patchDur := time.Since(patchStart)

	finalStart := time.Now()
	a.finish()
	finalDur := time.Since(finalStart)

	res.Timings = Timings{Metadata: metaDur, Patches: patchDur, Finalize: finalDur}
	res.files = make(map[string]lineage.Rope, len(a.files))
	for path, f := range a.files {
		if f.included {
			res.files[path] = f.rope
		}
	}
	res.origins = a.origins
	res.Tags = placeTags(tags, res.Commits)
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

// buildCommits converts parsed commits and puts their dates in order.
func buildCommits(raw []gitlog.Commit) []Commit {
	times := make([]int64, len(raw))
	usable := make([]bool, len(raw))
	for i, c := range raw {
		usable[i] = c.TimeOK
		if c.TimeOK {
			times[i] = c.Time.Unix()
		}
	}
	fixed := chronological(times, usable)
	out := make([]Commit, len(raw))
	for i, c := range raw {
		out[i] = Commit{
			Index:        i,
			Hash:         c.Hash,
			Time:         time.Unix(fixed[i], 0).UTC(),
			Recorded:     c.Time,
			Redated:      !c.TimeOK || fixed[i] != times[i],
			Author:       c.Author,
			Email:        c.Email,
			Subject:      c.Subject,
			Parents:      len(c.Parents),
			IsMerge:      len(c.Parents) > 1,
			Unconformity: -1,
		}
	}
	return out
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
		commits[i].Subject = "" // subjects name people: "Merge branch 'ada/fix'"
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
	for range a.r.Layers {
		a.growLayers()
	}
	return nil
}

func (a *analyzer) growLayers() {
	a.current = append(a.current, 0)
	a.deposits = append(a.deposits, 0)
	a.before = append(a.before, 0)
	a.isTouch = append(a.isTouch, false)
}

func (a *analyzer) walk(g git, raw []gitlog.Commit) error {
	return walkOps(g, raw, a.r.Options.Jobs, func(ci int, ops []fileOp, blobs *blobReader) error {
		a.beginCommit(ci)
		if err := a.applyOps(ci, ops, blobs); err != nil {
			return err
		}
		a.endCommit(ci)
		return nil
	})
}

func (a *analyzer) beginCommit(ci int) {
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
	if ci == a.displayStart {
		// The first displayed state carries everything deposited before it.
		a.r.history.start(a.current)
	}
	if ci >= a.displayStart {
		a.r.history.add(a.touched, a.before, a.current, ci == a.displayStart)
		a.r.Snapshots = append(a.r.Snapshots, Snapshot{
			CommitIndex: ci,
			Hash:        c.Hash,
			Time:        c.Time,
			Total:       a.total,
		})
	}
	for _, l := range a.touched {
		a.isTouch[l] = false
	}
	a.touched = a.touched[:0]
}

// touch remembers a layer's count before the current commit first changes it.
func (a *analyzer) touch(layer int) {
	if !a.isTouch[layer] {
		a.isTouch[layer] = true
		a.before[layer] = a.current[layer]
		a.touched = append(a.touched, int32(layer))
	}
}

// applyOps applies one commit. Operations arrive as deletions, then edits and
// renames, then creations, which is safe for type changes and for a file that
// is replaced by a directory of the same name.
func (a *analyzer) applyOps(ci int, ops []fileOp, blobs *blobReader) error {
	for i := range ops {
		op := &ops[i]
		switch op.kind {
		case opDrop:
			a.drop(op.oldPath)
		case opNonText:
			a.drop(op.oldPath)
			a.drop(op.newPath)
		case opCreate, opRewrite:
			a.drop(op.oldPath)
			a.create(ci, op.newPath, op.lines)
		case opEdit:
			if err := a.edit(ci, op, blobs); err != nil {
				return fmt.Errorf("%s at %s: %w", gitlog.CleanText(op.newPath), shortHash(a.r.Commits[ci].Hash), err)
			}
		}
	}
	return nil
}

func (a *analyzer) create(ci int, path string, lines int) {
	a.drop(path)
	f := &tracked{included: !a.matcher.Match(path)}
	if lines > 0 {
		run := lineage.Run{Owner: a.internOrigin(ci, path), N: int32(lines)}
		f.rope = lineage.Rope{run}
		if f.included {
			a.credit(run)
		}
	}
	a.files[path] = f
}

func (a *analyzer) edit(ci int, op *fileOp, blobs *blobReader) error {
	f, ok := a.files[op.oldPath]
	if !ok {
		// The old side was not text. A pure rename or mode change of such a
		// file leaves it untracked; a text diff means that an attribute forced
		// git to diff binary content.
		if len(op.edits) == 0 {
			return nil
		}
		info, err := blobs.describe([]string{op.newOID})
		if err != nil {
			return err
		}
		if !info[0].binary {
			a.create(ci, op.newPath, info[0].lines)
		}
		return nil
	}
	if op.oldPath != op.newPath {
		delete(a.files, op.oldPath)
		a.files[op.newPath] = f
		if included := !a.matcher.Match(op.newPath); included != f.included {
			for _, run := range f.rope {
				if included {
					a.credit(run)
				} else {
					a.remove(run)
				}
			}
			f.included = included
		}
	}
	if len(op.edits) == 0 {
		return nil
	}
	added := 0
	for _, e := range op.edits {
		added += e.NewCount
	}
	owner := int32(0)
	if added > 0 {
		owner = a.internOrigin(ci, op.newPath)
	}
	next, removed, err := f.rope.Apply(op.edits, owner)
	if err != nil {
		return err
	}
	f.rope = next
	if f.included {
		for _, run := range removed {
			a.remove(run)
		}
		if added > 0 {
			a.credit(lineage.Run{Owner: owner, N: int32(added)})
		}
	}
	return nil
}

func (a *analyzer) drop(path string) {
	f, ok := a.files[path]
	if !ok {
		return
	}
	if f.included {
		for _, run := range f.rope {
			a.remove(run)
		}
	}
	delete(a.files, path)
}

// remove takes lines out of the counts and records their lifetime.
func (a *analyzer) remove(run lineage.Run) {
	o := &a.origins[run.Owner]
	a.touch(o.Layer)
	a.current[o.Layer] -= run.N
	a.total -= int(run.N)
	a.curDeleted += int(run.N)
	d := a.curTime.Sub(a.r.Commits[o.Commit].Time)
	a.events[int64(d/time.Second)] += int(run.N)
}

// credit adds lines to the counts of the layer their origin belongs to.
func (a *analyzer) credit(run lineage.Run) {
	o := &a.origins[run.Owner]
	if o.Layer < 0 {
		o.Layer = a.layerFor(o.Commit, o.Lang, o.Dir)
	}
	a.touch(o.Layer)
	a.current[o.Layer] += run.N
	a.deposits[o.Layer] += int(run.N)
	a.total += int(run.N)
	a.curAdded += int(run.N)
}

// internOrigin names the commit, language and directory that wrote a line. Its
// layer is decided when the first line is counted.
func (a *analyzer) internOrigin(ci int, path string) int32 {
	key := originKey{Commit: ci, Lang: LanguageFor(path), Directory: gitlog.CleanText(DirectoryFor(path))}
	if id, ok := a.originIndex[key]; ok {
		return id
	}
	id := int32(len(a.origins))
	a.origins = append(a.origins, Origin{Commit: ci, Lang: key.Lang, Dir: key.Directory, Layer: -1})
	a.originIndex[key] = id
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
		FirstTime: a.r.Commits[ci].Time,
	})
	a.layerIndex[lk] = id
	a.growLayers()
	return id
}

func (a *analyzer) finish() {
	headTime := a.r.Repo.LastTime
	censored := make(map[int64]int)
	var oldest *OldestLine

	paths := make([]string, 0, len(a.files))
	for path, f := range a.files {
		if f.included {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	for _, path := range paths {
		a.finalizeFile(path, headTime, censored, &oldest)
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

// finalizeFile adds a file's surviving lines to the censored lifetimes and to
// the search for the oldest line.
func (a *analyzer) finalizeFile(path string, headTime time.Time, censored map[int64]int, oldest **OldestLine) {
	line := 1
	for _, run := range a.files[path].rope {
		c := &a.r.Commits[a.origins[run.Owner].Commit]
		censored[int64(headTime.Sub(c.Time)/time.Second)] += int(run.N)
		if *oldest == nil || c.Time.Before((*oldest).Time) {
			*oldest = &OldestLine{
				Path: gitlog.CleanText(path), Line: line, CommitIndex: c.Index,
				Hash: c.Hash, Time: c.Time, Author: c.Author,
			}
		}
		line += int(run.N)
	}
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
	a.r.history.remap(remap, len(keep))
	for i := range a.origins {
		if a.origins[i].Layer >= 0 && a.origins[i].Layer < len(remap) {
			a.origins[i].Layer = remap[a.origins[i].Layer]
		}
	}
	a.r.Layers = newLayers
}
