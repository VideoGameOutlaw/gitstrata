package render

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/VideoGameOutlaw/gitstrata/internal/analyze"
)

// Erosion must be visible: columns share one vertical scale and stand at their
// date, not at their commit number.
func TestTerminalScaleAndTime(t *testing.T) {
	t0 := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	rows := [][]int32{{100}, {100}, {100}, {50}}
	days := []int{0, 1, 2, 50} // three commits in two days, then a late erosion
	res := &analyze.Result{
		Repo:     analyze.Repo{Name: "r"},
		Options:  analyze.Options{By: "lang"},
		Interval: "month",
		Layers:   []analyze.Layer{{Label: "Go", Kind: "lang", TotalDeposit: 100, TotalSurviving: 50}},
	}
	for i, r := range rows {
		at := t0.AddDate(0, 0, days[i])
		res.Commits = append(res.Commits, analyze.Commit{Index: i, Time: at})
		res.Snapshots = append(res.Snapshots, analyze.Snapshot{CommitIndex: i, Time: at, Total: int(r[0])})
	}
	res.SetCounts(rows)
	out, err := Terminal(res, "field", 51, false)
	if err != nil {
		t.Fatal(err)
	}
	chart := strings.Split(out, "\n")[2:22]
	for i, row := range chart {
		want := strings.Repeat("0", 50)
		if i >= 10 {
			want += "0"
		}
		if row != want {
			t.Fatalf("row %d is %q, want %q", i, row, want)
		}
	}
}

func TestScaleBarIsTrue(t *testing.T) {
	for _, span := range []time.Duration{time.Hour, 26 * time.Hour, 60 * 24 * time.Hour, 3 * 365 * 24 * time.Hour, 30 * 365 * 24 * time.Hour} {
		bar, label := scaleBar(span)
		if bar < 20 || bar > 200 {
			t.Errorf("%v: bar %.0f %s", span, bar, label)
		}
	}
	bar, label := scaleBar(60 * 24 * time.Hour)
	if label != "1 week" || math.Abs(bar-(chartX1-chartX0)*7/60) > 0.01 {
		t.Errorf("60 days: %.1f px is labelled %s", bar, label)
	}
	if bar, _ := scaleBar(0); bar != 0 {
		t.Error("a single instant has no scale")
	}
}

func TestAxisTicksNameTheYear(t *testing.T) {
	first := time.Date(2014, 5, 13, 9, 0, 0, 0, time.UTC)
	for _, days := range []int{0, 1, 3, 20, 100, 400, 900, 4000, 20000} {
		last := first.AddDate(0, 0, days)
		ticks := AxisTicks(first, last, 8, 0, 100)
		if len(ticks) == 0 || len(ticks) > 8 {
			t.Errorf("%d days: %d ticks", days, len(ticks))
		}
		for _, tick := range ticks {
			if !strings.Contains(tick.Label, tick.Time.Format("2006")) {
				t.Errorf("%d days: label %q", days, tick.Label)
			}
		}
	}
}

func TestLabelsNeverOverlap(t *testing.T) {
	var marks []fossilMark
	for i := 0; i < 16; i++ {
		marks = append(marks, fossilMark{x: chartX0 + float64(i*i)*3, kind: []string{"leaf", "ammonite", "trilobite", "star"}[i%4], label: strings.Repeat("w", 4+i*3)})
	}
	placed := placeLabels(marks)
	if len(placed) < 6 {
		t.Fatalf("only %d labels placed", len(placed))
	}
	for i, a := range placed {
		for _, b := range placed[:i] {
			half := float64(len([]rune(a.label))+len([]rune(b.label))) * labelWidth / 2
			if a.tier == b.tier && a.tx-b.tx < half && b.tx-a.tx < half {
				t.Errorf("%q and %q overlap", a.label, b.label)
			}
		}
	}
}

func TestEveryShapeRenders(t *testing.T) {
	one := fixture()
	one.Commits, one.Snapshots, one.Layers = one.Commits[:1], one.Snapshots[:1], one.Layers[:1]
	one.Tags, one.Unconformities = nil, nil
	one.SetCounts([][]int32{{120}})
	svg, err := SVG(one, "field", true)
	if err != nil {
		t.Fatal(err)
	}
	// The only layer spans the chart from side to side.
	if !strings.Contains(svg, `d="M92.0 684.0L1024.0`) || strings.Contains(svg, "NaN") {
		t.Error("a single commit draws no stratum")
	}
	if !strings.Contains(svg, "1 COMMIT ") || !strings.Contains(svg, `role="group"`) {
		t.Error("title block or role")
	}
}
