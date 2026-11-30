package render

import (
	"encoding/json"
	"encoding/xml"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/VideoGameOutlaw/gitstrata/internal/analyze"
)

var update = flag.Bool("update", false, "update golden files")

func fixture() *analyze.Result {
	t0 := time.Date(2020, 1, 6, 9, 0, 0, 0, time.UTC)
	times := []time.Time{
		t0,
		t0.AddDate(0, 1, 0),
		t0.AddDate(0, 3, 0),
		t0.AddDate(0, 6, 0),
		t0.AddDate(1, 0, 0),
	}
	commits := []analyze.Commit{
		{Index: 0, Hash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Time: times[0], Author: "Ada Voss", Subject: "initial", Period: 0, Added: 120, After: 120},
		{Index: 1, Hash: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Time: times[1], Author: "Emil Kryger", Subject: "add layer", Period: 1, Added: 90, Deleted: 20, Before: 120, After: 190},
		{Index: 2, Hash: "cccccccccccccccccccccccccccccccccccccccc", Time: times[2], Author: "Ada Voss", Subject: "erode", Period: 2, Deleted: 80, Before: 190, After: 140},
		{Index: 3, Hash: "dddddddddddddddddddddddddddddddddddddddd", Time: times[3], Author: "Junko Hale", Subject: "add", Period: 3, Added: 70, Before: 140, After: 210},
		{Index: 4, Hash: "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", Time: times[4], Author: "Emil Kryger", Subject: "final", Period: 4, Added: 30, Deleted: 10, Before: 210, After: 230},
	}
	layers := []analyze.Layer{
		{ID: 0, Key: "0", Label: "2020-01", Kind: "period", FirstTime: t0, TotalDeposit: 120, TotalSurviving: 80},
		{ID: 1, Key: "1", Label: "2020-02", Kind: "period", FirstTime: times[1], TotalDeposit: 90, TotalSurviving: 55},
		{ID: 2, Key: "2", Label: "2020-04", Kind: "period", FirstTime: times[2], TotalDeposit: 20, TotalSurviving: 10},
		{ID: 3, Key: "3", Label: "2020-07", Kind: "period", FirstTime: times[3], TotalDeposit: 70, TotalSurviving: 60},
		{ID: 4, Key: "4", Label: "2021-01", Kind: "period", FirstTime: times[4], TotalDeposit: 30, TotalSurviving: 25},
	}
	counts := [][]int32{
		{120, 0, 0, 0, 0},
		{100, 90, 0, 0, 0},
		{60, 60, 20, 0, 0},
		{55, 50, 15, 70, 0},
		{80, 55, 10, 60, 25},
	}
	var snaps []analyze.Snapshot
	for i, c := range counts {
		total := 0
		for _, v := range c {
			total += int(v)
		}
		snaps = append(snaps, analyze.Snapshot{CommitIndex: i, Hash: commits[i].Hash, Time: times[i], Total: total})
	}
	res := &analyze.Result{
		Repo: analyze.Repo{
			Name: "sample-repo", Head: "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", Branch: "main",
			FirstTime: times[0], LastTime: times[4], CommitCount: 5,
		},
		Options:  analyze.Options{By: "period", Interval: "month"},
		Interval: "month",
		Periods: []analyze.Period{
			{Index: 0, Start: times[0], Label: "2020-01"},
			{Index: 1, Start: times[1], Label: "2020-02"},
			{Index: 2, Start: times[2], Label: "2020-04"},
			{Index: 3, Start: times[3], Label: "2020-07"},
			{Index: 4, Start: times[4], Label: "2021-01"},
		},
		Commits:   commits,
		Layers:    layers,
		Snapshots: snaps,
		Tags:      []analyze.Tag{{Name: "v1.0", CommitIndex: 3, Hash: commits[3].Hash, Time: times[3]}},
		Unconformities: []analyze.Unconformity{
			{Index: 0, CommitIndex: 2, Hash: commits[2].Hash, Time: times[2], Deleted: 80, Before: 190, After: 140, Subject: "erode"},
		},
		Stats: analyze.Stats{
			TotalSurviving: 230, TotalDeposited: 330,
			HalfLife:       analyze.KM{Total: 300, Events: 70, Censored: 230, HalfLifeDays: 420, SurvivalAtEnd: 0.42, ObservationDay: 900},
			Oldest:         &analyze.OldestLine{Path: "src/main.go", Line: 12, CommitIndex: 0, Hash: commits[0].Hash, Time: times[0], Author: "Ada Voss"},
			BiggestErosion: &analyze.BiggestErosion{CommitIndex: 2, Hash: commits[2].Hash, Time: times[2], Deleted: 80, Before: 190, After: 140, Subject: "erode"},
		},
	}
	res.SetCounts(counts)
	return res
}

func TestSVGWellFormed(t *testing.T) {
	for _, theme := range []string{"field", "ink", "night"} {
		svg, err := SVG(fixture(), theme, false)
		if err != nil {
			t.Fatal(err)
		}
		dec := xml.NewDecoder(strings.NewReader(svg))
		for {
			_, err := dec.Token()
			if err != nil {
				if err == io.EOF {
					break
				}
				t.Fatalf("%s: invalid XML: %v", theme, err)
			}
		}
		if !strings.Contains(svg, "GITSTRATA") || !strings.Contains(svg, `id="lith-limestone"`) {
			t.Fatalf("%s: missing expected content", theme)
		}
	}
}

func TestHTMLIsSelfContained(t *testing.T) {
	html, err := HTML(fixture(), "field")
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`src="http`, `href="http`, `@import`} {
		if strings.Contains(html, bad) {
			t.Fatalf("HTML contains external reference %q", bad)
		}
	}
	if !strings.HasPrefix(html, "<!doctype html>") || !strings.Contains(html, `id="gs-data"`) || !strings.Contains(html, "Replay deposit") {
		t.Fatal("HTML is missing expected content")
	}
}

func TestJSONValid(t *testing.T) {
	data, err := JSON(fixture(), "field")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if doc["tool"] != "gitstrata" {
		t.Fatalf("tool = %v", doc["tool"])
	}
	stats, ok := doc["stats"].(map[string]any)
	if !ok || stats["total_surviving"].(float64) != 230 {
		t.Fatalf("stats = %v", doc["stats"])
	}
}

func TestTerminalGolden(t *testing.T) {
	got, err := Terminal(fixture(), "field", 60, false)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join("testdata", "terminal.golden")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden (run go test -update): %v", err)
	}
	if string(want) != got {
		t.Fatalf("terminal output changed:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

func TestSVGWithNoTextLines(t *testing.T) {
	res := fixture()
	res.Layers = nil
	for i := range res.Snapshots {
		res.Snapshots[i].Total = 0
	}
	res.SetCounts(make([][]int32, len(res.Snapshots)))
	res.Stats.TotalSurviving = 0
	res.Stats.Oldest = nil
	res.Stats.BiggestErosion = nil
	for _, theme := range []string{"field", "night"} {
		svg, err := SVG(res, theme, false)
		if err != nil {
			t.Fatal(err)
		}
		dec := xml.NewDecoder(strings.NewReader(svg))
		for {
			_, err := dec.Token()
			if err != nil {
				if err == io.EOF {
					break
				}
				t.Fatalf("%s: %v", theme, err)
			}
		}
	}
	if _, err := Terminal(res, "field", 64, false); err != nil {
		t.Fatal(err)
	}
}
