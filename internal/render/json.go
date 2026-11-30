package render

import (
	"bytes"
	"encoding/json"
	"time"

	"github.com/VideoGameOutlaw/gitstrata/internal/analyze"
)

// Version is the tool version reported in JSON and the HTML footer.
const Version = "0.1.0"

const methodText = "Compared every first-parent commit with its first parent (`git diff-tree -p -U0 -M50%`), maintaining per-file run-length line ownership. Each line is attributed to the commit that introduced it; deletions remove that claim. Survivorship is counted per calendar period at every commit. Half-life is a Kaplan-Meier product-limit estimate with right censoring at HEAD. No per-period git blame was used."

// JSONDoc is the stable machine-readable output.
type JSONDoc struct {
	Tool           string          `json:"tool"`
	Version        string          `json:"version"`
	Method         string          `json:"method"`
	Repository     jsonRepo        `json:"repository"`
	Options        jsonOptions     `json:"options"`
	Interval       string          `json:"interval"`
	DisplayStart   int             `json:"display_start"`
	Periods        []jsonPeriod    `json:"periods"`
	Layers         []jsonLayer     `json:"layers"`
	Commits        []jsonCommit    `json:"commits"`
	Snapshots      []jsonSnapshot  `json:"snapshots"`
	Tags           []jsonTag       `json:"tags"`
	Unconformities []jsonUnconform `json:"unconformities"`
	Stats          jsonStats       `json:"stats"`
}

type jsonRepo struct {
	Root        string `json:"root"`
	Name        string `json:"name"`
	Head        string `json:"head"`
	Branch      string `json:"branch"`
	FirstCommit string `json:"first_commit"`
	LastCommit  string `json:"last_commit"`
	Commits     int    `json:"commits"`
	Redated     int    `json:"redated_commits"`
}

type jsonOptions struct {
	By        string   `json:"by"`
	Interval  string   `json:"interval"`
	Since     *string  `json:"since"`
	Exclude   []string `json:"exclude,omitempty"`
	Anonymize bool     `json:"anonymize"`
}

type jsonPeriod struct {
	Index int    `json:"index"`
	Start string `json:"start"`
	Label string `json:"label"`
}

type jsonLayer struct {
	ID             int    `json:"id"`
	Key            string `json:"key"`
	Label          string `json:"label"`
	Kind           string `json:"kind"`
	Color          string `json:"color"`
	Lithology      string `json:"lithology"`
	FirstTime      string `json:"first_time,omitempty"`
	TotalDeposit   int    `json:"total_deposited"`
	TotalSurviving int    `json:"total_surviving"`
}

type jsonCommit struct {
	Index        int    `json:"index"`
	Hash         string `json:"hash"`
	Time         string `json:"time"`
	Recorded     string `json:"recorded_time,omitempty"`
	Author       string `json:"author"`
	Subject      string `json:"subject"`
	Parents      int    `json:"parents"`
	Period       int    `json:"period"`
	Added        int    `json:"added"`
	Deleted      int    `json:"deleted"`
	Before       int    `json:"before"`
	After        int    `json:"after"`
	Unconformity int    `json:"unconformity"`
}

type jsonSnapshot struct {
	CommitIndex int     `json:"commit_index"`
	Hash        string  `json:"hash"`
	Time        string  `json:"time"`
	Total       int     `json:"total"`
	Counts      []int32 `json:"counts"`
}

type jsonTag struct {
	Name        string `json:"name"`
	CommitIndex int    `json:"commit_index"`
	Hash        string `json:"hash"`
	Time        string `json:"time"`
}

type jsonUnconform struct {
	Index       int    `json:"index"`
	CommitIndex int    `json:"commit_index"`
	Hash        string `json:"hash"`
	Time        string `json:"time"`
	Deleted     int    `json:"deleted"`
	Before      int    `json:"before"`
	After       int    `json:"after"`
	Subject     string `json:"subject"`
}

type jsonKM struct {
	Total          int     `json:"total"`
	Events         int     `json:"events"`
	Censored       int     `json:"censored"`
	HalfLifeDays   float64 `json:"half_life_days"`
	AtLeastDays    float64 `json:"at_least_days,omitempty"`
	IsCensored     bool    `json:"is_censored"`
	SurvivalAtEnd  float64 `json:"survival_at_end"`
	ObservationDay float64 `json:"observation_days"`
}

type jsonOldest struct {
	Path        string `json:"path"`
	Line        int    `json:"line"`
	CommitIndex int    `json:"commit_index"`
	Hash        string `json:"hash"`
	Time        string `json:"time"`
	Author      string `json:"author"`
}

type jsonErosion struct {
	CommitIndex int    `json:"commit_index"`
	Hash        string `json:"hash"`
	Time        string `json:"time"`
	Deleted     int    `json:"deleted"`
	Before      int    `json:"before"`
	After       int    `json:"after"`
	Subject     string `json:"subject"`
}

type jsonStats struct {
	TotalSurviving int          `json:"total_surviving"`
	TotalDeposited int          `json:"total_deposited"`
	HalfLife       jsonKM       `json:"kaplan_meier"`
	Oldest         *jsonOldest  `json:"oldest_surviving_line"`
	BiggestErosion *jsonErosion `json:"biggest_erosion"`
}

// JSON serialises a result with two-space indentation.
func JSON(res *analyze.Result, theme string) ([]byte, error) {
	styles := StyleLayers(res, PaletteFor(theme))
	doc := JSONDoc{
		Tool:    "gitstrata",
		Version: Version,
		Method:  methodText,
		Repository: jsonRepo{
			Root:        res.Repo.Root,
			Name:        res.Repo.Name,
			Head:        res.Repo.Head,
			Branch:      res.Repo.Branch,
			FirstCommit: res.Repo.FirstTime.Format(time.RFC3339),
			LastCommit:  res.Repo.LastTime.Format(time.RFC3339),
			Commits:     len(res.Commits),
			Redated:     res.Repo.Redated,
		},
		Options: jsonOptions{
			By:        res.Options.By,
			Interval:  res.Options.Interval,
			Exclude:   res.Options.Exclude,
			Anonymize: res.Options.Anonymize,
		},
		Interval:     res.Interval,
		DisplayStart: res.DisplayStart,
	}
	if res.Options.Since != nil {
		s := res.Options.Since.Format(time.RFC3339)
		doc.Options.Since = &s
	}
	for _, p := range res.Periods {
		doc.Periods = append(doc.Periods, jsonPeriod{Index: p.Index, Start: p.Start.Format(time.RFC3339), Label: p.Label})
	}
	for i, l := range res.Layers {
		first := ""
		if !l.FirstTime.IsZero() {
			first = l.FirstTime.Format(time.RFC3339)
		}
		st := styles[i]
		doc.Layers = append(doc.Layers, jsonLayer{
			ID: l.ID, Key: l.Key, Label: l.Label, Kind: l.Kind,
			Color: st.Fill.Hex(), Lithology: st.Lithology, FirstTime: first,
			TotalDeposit: l.TotalDeposit, TotalSurviving: l.TotalSurviving,
		})
	}
	for _, c := range res.Commits {
		recorded := ""
		if c.Redated {
			recorded = "unusable"
			if !c.Recorded.IsZero() {
				recorded = c.Recorded.Format(time.RFC3339)
			}
		}
		doc.Commits = append(doc.Commits, jsonCommit{
			Index: c.Index, Hash: c.Hash, Time: c.Time.Format(time.RFC3339), Recorded: recorded,
			Author: c.Author, Subject: c.Subject, Parents: c.Parents, Period: c.Period,
			Added: c.Added, Deleted: c.Deleted, Before: c.Before, After: c.After,
			Unconformity: c.Unconformity,
		})
	}
	for _, t := range res.Tags {
		doc.Tags = append(doc.Tags, jsonTag{Name: t.Name, CommitIndex: t.CommitIndex, Hash: t.Hash, Time: t.Time.Format(time.RFC3339)})
	}
	if doc.Tags == nil {
		doc.Tags = []jsonTag{}
	}
	for _, u := range res.Unconformities {
		doc.Unconformities = append(doc.Unconformities, jsonUnconform{
			Index: u.Index, CommitIndex: u.CommitIndex, Hash: u.Hash, Time: u.Time.Format(time.RFC3339),
			Deleted: u.Deleted, Before: u.Before, After: u.After, Subject: u.Subject,
		})
	}
	if doc.Unconformities == nil {
		doc.Unconformities = []jsonUnconform{}
	}
	km := res.Stats.HalfLife
	doc.Stats = jsonStats{
		TotalSurviving: res.Stats.TotalSurviving,
		TotalDeposited: res.Stats.TotalDeposited,
		HalfLife: jsonKM{
			Total: km.Total, Events: km.Events, Censored: km.Censored,
			HalfLifeDays: km.HalfLifeDays, AtLeastDays: km.AtLeastDays,
			IsCensored: km.IsCensored, SurvivalAtEnd: km.SurvivalAtEnd,
			ObservationDay: km.ObservationDay,
		},
	}
	if o := res.Stats.Oldest; o != nil {
		doc.Stats.Oldest = &jsonOldest{
			Path: o.Path, Line: o.Line, CommitIndex: o.CommitIndex, Hash: o.Hash,
			Time: o.Time.Format(time.RFC3339), Author: o.Author,
		}
	}
	if e := res.Stats.BiggestErosion; e != nil {
		doc.Stats.BiggestErosion = &jsonErosion{
			CommitIndex: e.CommitIndex, Hash: e.Hash, Time: e.Time.Format(time.RFC3339),
			Deleted: e.Deleted, Before: e.Before, After: e.After, Subject: e.Subject,
		}
	}
	if doc.Layers == nil {
		doc.Layers = []jsonLayer{}
	}
	if doc.Commits == nil {
		doc.Commits = []jsonCommit{}
	}
	doc.Snapshots = []jsonSnapshot{}
	if doc.Periods == nil {
		doc.Periods = []jsonPeriod{}
	}
	head, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	// The snapshots are written one per line as they are reconstructed, so that
	// commits times layers counts never exist as Go values. The newline in the
	// marker cannot occur inside a JSON string.
	marker := []byte("\n  \"snapshots\": [")
	at := bytes.Index(head, marker) + len(marker)
	var out bytes.Buffer
	out.Write(head[:at])
	res.EachCounts(func(i int, counts []int32) {
		s := res.Snapshots[i]
		if i > 0 {
			out.WriteByte(',')
		}
		out.WriteString("\n    ")
		line, lerr := json.Marshal(jsonSnapshot{
			CommitIndex: s.CommitIndex, Hash: s.Hash, Time: s.Time.Format(time.RFC3339),
			Total: s.Total, Counts: counts,
		})
		if lerr != nil {
			err = lerr
		}
		out.Write(line)
	})
	if len(res.Snapshots) > 0 {
		out.WriteString("\n  ")
	}
	out.Write(head[at:])
	return out.Bytes(), err
}
