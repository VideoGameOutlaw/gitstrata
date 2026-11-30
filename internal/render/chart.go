package render

import (
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/VideoGameOutlaw/gitstrata/internal/analyze"
)

// Sample is one x position of the section, optionally thinned for rendering.
type Sample struct {
	CommitIndex int
	Time        time.Time
	Total       int
	Counts      []int32
}

// BuildSamples thins the full set of snapshots while preserving the commits
// that matter most: the ends, unconformities and tagged horizons.
func BuildSamples(res *analyze.Result, max int) []Sample {
	n := len(res.Snapshots)
	if n == 0 {
		return nil
	}
	if max <= 0 || n <= max {
		idx := make([]int, n)
		for i := range idx {
			idx[i] = i
		}
		return samplesAt(res, idx)
	}
	selected := make(map[int]struct{})
	selected[0] = struct{}{}
	selected[n-1] = struct{}{}
	for i := 0; i < max; i++ {
		idx := int(math.Round(float64(i) * float64(n-1) / float64(max-1)))
		selected[idx] = struct{}{}
	}
	byCommit := make(map[int]int, n)
	for i, s := range res.Snapshots {
		byCommit[s.CommitIndex] = i
	}
	for _, u := range res.Unconformities {
		if i, ok := byCommit[u.CommitIndex]; ok {
			if i >= 0 && i < n {
				selected[i] = struct{}{}
			}
		}
	}
	tags := res.Tags
	if len(tags) > 12 {
		stride := float64(len(tags)-1) / 11
		picked := make([]analyze.Tag, 0, 12)
		for i := 0; i < 12; i++ {
			picked = append(picked, tags[int(math.Round(float64(i)*stride))])
		}
		tags = picked
	}
	for _, t := range tags {
		if i, ok := byCommit[t.CommitIndex]; ok {
			selected[i] = struct{}{}
		}
	}
	idx := make([]int, 0, len(selected))
	for i := range selected {
		idx = append(idx, i)
	}
	sort.Ints(idx)
	return samplesAt(res, idx)
}

func samplesAt(res *analyze.Result, idx []int) []Sample {
	counts := res.CountsAt(idx)
	out := make([]Sample, len(idx))
	for k, i := range idx {
		s := res.Snapshots[i]
		out[k] = Sample{CommitIndex: s.CommitIndex, Time: s.Time, Total: s.Total, Counts: counts[k]}
	}
	return out
}

// Geom maps samples and stacked counts into SVG coordinates.
type Geom struct {
	X0, X1, Y0, Y1 float64
	Max            int
	Samples        []Sample
	X              []float64
	Bounds         [][]float64 // [sample][layer boundary], bottom to top
}

// NewGeom computes a monotonic time axis and wavy, stacked contacts.
func NewGeom(samples []Sample, layers int, maxTotal int, x0, x1, y0, y1 float64) *Geom {
	g := &Geom{X0: x0, X1: x1, Y0: y0, Y1: y1, Max: maxTotal, Samples: samples}
	if len(samples) == 0 {
		return g
	}
	if g.Max < 1 {
		g.Max = 1
	}
	if len(samples) == 1 {
		// One commit still makes a layer with a left and a right side.
		samples = append(samples, samples[0])
		g.Samples = samples
	}
	times := make([]time.Time, len(samples))
	prev := samples[0].Time
	for i, s := range samples {
		t := s.Time
		if t.Before(prev) {
			t = prev
		}
		times[i] = t
		prev = t
	}
	first := times[0]
	last := times[len(times)-1]
	span := last.Sub(first)
	g.X = make([]float64, len(samples))
	for i, t := range times {
		at := float64(i) / float64(len(samples)-1) // all at one instant: spread evenly
		if span > 0 {
			at = float64(t.Sub(first)) / float64(span)
		}
		g.X[i] = x0 + at*(x1-x0)
	}
	g.Bounds = make([][]float64, len(samples))
	scale := (y1 - y0) / float64(g.Max)
	for i, s := range samples {
		bounds := make([]float64, layers+1)
		cum := 0
		for k := 0; k <= layers; k++ {
			if k > 0 {
				cum += int(s.Counts[k-1])
			}
			base := y1 - float64(cum)*scale
			thickness := 0.0
			if k > 0 && k <= layers {
				thickness = float64(s.Counts[k-1]) * scale
			} else if k < layers {
				thickness = float64(s.Counts[k]) * scale
			}
			amp := math.Min(1.15, thickness*0.30)
			if k == 0 || k == layers {
				amp *= 0.55
			}
			wave := amp * (0.65*math.Sin(g.X[i]*0.021+float64(k)*1.7) + 0.35*math.Sin(g.X[i]*0.047+float64(k)*0.8+1.3))
			y := base + wave
			if y < y0 {
				y = y0
			}
			if y > y1 {
				y = y1
			}
			bounds[k] = y
		}
		g.Bounds[i] = bounds
	}
	return g
}

// YForTotal maps a line count to the vertical scale without wave offset.
func (g *Geom) YForTotal(total int) float64 {
	if g.Max < 1 {
		return g.Y1
	}
	return g.Y1 - float64(total)/float64(g.Max)*(g.Y1-g.Y0)
}

// TopYAt returns the top surface height at x.
func (g *Geom) TopYAt(x float64) float64 {
	if len(g.X) == 0 || len(g.Bounds) == 0 {
		return g.Y0
	}
	i := sort.SearchFloat64s(g.X, x)
	if i >= len(g.X) {
		i = len(g.X) - 1
	}
	if i > 0 {
		prev := i - 1
		if math.Abs(g.X[prev]-x) < math.Abs(g.X[i]-x) {
			i = prev
		}
	}
	return g.Bounds[i][len(g.Bounds[i])-1]
}

// XForCommit returns the position of a commit, or of the sample before it when
// the commit was thinned out.
func (g *Geom) XForCommit(ci int) (float64, bool) {
	i := sort.Search(len(g.Samples), func(i int) bool { return g.Samples[i].CommitIndex > ci }) - 1
	if i < 0 {
		return 0, false
	}
	return g.X[i], true
}

// AxisTick is one labelled x-axis position.
type AxisTick struct {
	Time  time.Time
	Label string
	X     float64
}

var axisSteps = []struct {
	years, months, days int
	format              string
}{
	{0, 0, 1, "2 Jan 2006"}, {0, 0, 2, "2 Jan 2006"}, {0, 0, 5, "2 Jan 2006"}, {0, 0, 14, "2 Jan 2006"},
	{0, 1, 0, "Jan 2006"}, {0, 2, 0, "Jan 2006"}, {0, 3, 0, "Jan 2006"}, {0, 6, 0, "Jan 2006"},
	{1, 0, 0, "2006"}, {2, 0, 0, "2006"}, {5, 0, 0, "2006"}, {10, 0, 0, "2006"}, {20, 0, 0, "2006"},
	{50, 0, 0, "2006"}, {100, 0, 0, "2006"}, {500, 0, 0, "2006"}, {1000, 0, 0, "2006"},
}

// AxisTicks produces a readable set of date labels for the chart width: the
// finest calendar step that gives at most maxTicks labels. A section that is
// too short for two labels gets the dates of its ends.
func AxisTicks(first, last time.Time, maxTicks int, x0, x1 float64) []AxisTick {
	for _, step := range axisSteps {
		var t time.Time
		switch {
		case step.days > 0:
			t = time.Date(first.Year(), first.Month(), first.Day(), 0, 0, 0, 0, time.UTC)
		case step.months > 0:
			m := (int(first.Month())-1)/step.months*step.months + 1
			t = time.Date(first.Year(), time.Month(m), 1, 0, 0, 0, 0, time.UTC)
		default:
			t = time.Date(first.Year()/step.years*step.years, 1, 1, 0, 0, 0, 0, time.UTC)
		}
		var out []AxisTick
		for ; !t.After(last) && len(out) <= maxTicks; t = t.AddDate(step.years, step.months, step.days) {
			if x, ok := timeX(first, last, t, x0, x1); ok {
				out = append(out, AxisTick{Time: t, Label: t.Format(step.format), X: x})
			}
		}
		if len(out) > maxTicks {
			continue
		}
		if len(out) >= 2 {
			return out
		}
		break
	}
	const day = "2 Jan 2006"
	if first.Format(day) == last.Format(day) {
		return []AxisTick{{Time: first, Label: first.Format(day), X: (x0 + x1) / 2}}
	}
	return []AxisTick{{Time: first, Label: first.Format(day), X: x0}, {Time: last, Label: last.Format(day), X: x1}}
}

func timeX(first, last time.Time, t time.Time, x0, x1 float64) (float64, bool) {
	if last.Before(first) || !last.After(first) {
		return 0, false
	}
	if t.Before(first) || t.After(last) {
		return 0, false
	}
	return x0 + float64(t.Sub(first))/float64(last.Sub(first))*(x1-x0), true
}

func fmtNum(n int) string {
	if n < 0 {
		return "-" + fmtNum(-n)
	}
	s := ""
	for {
		rem := n % 1000
		n /= 1000
		if n == 0 {
			s = itoa(rem) + s
			break
		}
		part := itoa(rem)
		for len(part) < 3 {
			part = "0" + part
		}
		s = "," + part + s
	}
	return s
}

// plural formats a count with its noun.
func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmtNum(n) + " " + noun + "s"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [24]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func daysString(days float64, censored bool) string {
	if days <= 0 {
		return "0 days"
	}
	if days < 365 {
		if censored {
			return "> " + itoa(int(math.Ceil(days))) + " days"
		}
		return itoa(int(math.Round(days))) + " days"
	}
	years := days / 365.25
	if censored {
		return "> " + fmt.Sprintf("%.1f years", years)
	}
	return fmt.Sprintf("%.1f years", years)
}
