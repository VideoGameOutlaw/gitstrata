package analyze

import (
	"fmt"
	"time"

	"github.com/VideoGameOutlaw/gitstrata/internal/lineage"
)

// Options controls an analysis run.
type Options struct {
	By        string
	Interval  string
	Since     *time.Time
	Exclude   []string
	Anonymize bool
}

// Validate checks enum-like options.
func (o *Options) Validate() error {
	if o.By == "" {
		o.By = "period"
	}
	switch o.By {
	case "period", "author", "lang", "dir":
	default:
		return fmt.Errorf("unknown --by value %q (want period, author, lang or dir)", o.By)
	}
	if o.Interval == "" {
		o.Interval = IntervalAuto
	}
	if !validInterval(o.Interval) {
		return fmt.Errorf("unknown --interval value %q", o.Interval)
	}
	return nil
}

// Repo describes the analysed repository.
type Repo struct {
	Root        string
	Name        string
	Head        string
	Branch      string
	FirstTime   time.Time
	LastTime    time.Time
	CommitCount int
}

// Commit is one first-parent commit.
type Commit struct {
	Index        int
	Hash         string
	Time         time.Time
	Author       string
	Email        string
	Subject      string
	Parents      int
	Period       int // index into Result.Periods, or -1 before --since
	Added        int
	Deleted      int
	Before       int
	After        int
	IsMerge      bool
	Unconformity int // index into Result.Unconformities, or -1
}

// Period is one calendar bucket in the x axis.
type Period struct {
	Index int
	Start time.Time
	Label string
}

// Layer is one strata unit.
type Layer struct {
	ID             int
	Key            string
	Label          string
	Kind           string // period, author, lang, dir
	FirstTime      time.Time
	TotalDeposit   int
	TotalSurviving int
}

// Snapshot is the state of every layer after one commit.
type Snapshot struct {
	CommitIndex int
	Hash        string
	Time        time.Time
	Counts      []int32
	Total       int
}

// MaxCount returns the largest layer count in the snapshot.
func (s Snapshot) MaxCount() int {
	m := 0
	for _, v := range s.Counts {
		if int(v) > m {
			m = int(v)
		}
	}
	return m
}

// Tag is a git ref mapped onto the first-parent history.
type Tag struct {
	Name        string
	CommitIndex int
	Hash        string
	Time        time.Time
}

// Unconformity marks a commit that removed a large part of the section.
type Unconformity struct {
	Index       int
	CommitIndex int
	Hash        string
	Time        time.Time
	Deleted     int
	Before      int
	After       int
	Subject     string
}

// OldestLine is the earliest-deposited line still present at HEAD.
type OldestLine struct {
	Path        string
	Line        int
	CommitIndex int
	Hash        string
	Time        time.Time
	Author      string
}

// BiggestErosion is the single largest deletion in the analysed history.
type BiggestErosion struct {
	CommitIndex int
	Hash        string
	Time        time.Time
	Deleted     int
	Before      int
	After       int
	Subject     string
}

// Stats summarises survivorship.
type Stats struct {
	TotalSurviving int
	TotalDeposited int
	HalfLife       KM
	Oldest         *OldestLine
	BiggestErosion *BiggestErosion
}

// Timings records where time was spent.
type Timings struct {
	Metadata time.Duration
	Patches  time.Duration
	Finalize time.Duration
}

// Result is a complete analysis, shared by every renderer.
type Result struct {
	Repo           Repo
	Options        Options
	Interval       string
	Periods        []Period
	Commits        []Commit
	Layers         []Layer
	Snapshots      []Snapshot
	Tags           []Tag
	Unconformities []Unconformity
	Stats          Stats
	DisplayStart   int
	Timings        Timings

	files   map[string]lineage.Rope
	origins []Origin
}

// Origin records where a line came from. Lines deposited by the same commit
// in the same language and directory share one Origin.
type Origin struct {
	Commit int
	Lang   string
	Dir    string
	Layer  int
}

// FileLineOwners returns the commit hash owning each line of path at HEAD.
func (r *Result) FileLineOwners(path string) ([]string, bool) {
	rope, ok := r.files[path]
	if !ok {
		return nil, false
	}
	out := make([]string, 0, rope.Len())
	for _, run := range rope {
		o := r.origins[run.Owner]
		hash := r.Commits[o.Commit].Hash
		for i := int32(0); i < run.N; i++ {
			out = append(out, hash)
		}
	}
	return out, true
}

// TrackedFiles lists files present in the model at HEAD.
func (r *Result) TrackedFiles() []string {
	out := make([]string, 0, len(r.files))
	for p := range r.files {
		out = append(out, p)
	}
	return out
}

// MaxTotal is the largest total surviving line count over the displayed range.
func (r *Result) MaxTotal() int {
	m := 0
	for _, s := range r.Snapshots {
		if s.Total > m {
			m = s.Total
		}
	}
	return m
}

// FinalTotal is the total surviving line count at the last snapshot.
func (r *Result) FinalTotal() int {
	if len(r.Snapshots) == 0 {
		return 0
	}
	return r.Snapshots[len(r.Snapshots)-1].Total
}

// FirstDisplayTime is the timestamp of the first displayed snapshot.
func (r *Result) FirstDisplayTime() time.Time {
	if len(r.Snapshots) == 0 {
		return r.Repo.FirstTime
	}
	return r.Snapshots[0].Time
}

// LastDisplayTime is the timestamp of the last displayed snapshot.
func (r *Result) LastDisplayTime() time.Time {
	if len(r.Snapshots) == 0 {
		return r.Repo.LastTime
	}
	return r.Snapshots[len(r.Snapshots)-1].Time
}
