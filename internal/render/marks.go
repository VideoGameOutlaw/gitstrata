package render

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/VideoGameOutlaw/gitstrata/internal/analyze"
)

func clipLabel(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// clipMiddle keeps both ends, because long layer names often share a prefix.
func clipMiddle(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	head := n / 2
	return string(r[:head]) + "…" + string(r[len(r)-(n-1-head):])
}

// scaleBar returns a bar that is true to the time axis and at most 200 px long.
func scaleBar(span time.Duration) (float64, string) {
	if span <= 0 {
		return 0, ""
	}
	const day = 24 * time.Hour
	best, label := 0.0, ""
	for _, u := range []struct {
		d     time.Duration
		label string
	}{
		{time.Minute, "1 minute"}, {10 * time.Minute, "10 minutes"}, {time.Hour, "1 hour"}, {6 * time.Hour, "6 hours"},
		{day, "1 day"}, {2 * day, "2 days"}, {7 * day, "1 week"}, {14 * day, "2 weeks"}, {30 * day, "30 days"},
		{91 * day, "91 days"}, {182 * day, "182 days"}, {365 * day, "1 year"}, {2 * 365 * day, "2 years"},
		{5 * 365 * day, "5 years"}, {10 * 365 * day, "10 years"}, {20 * 365 * day, "20 years"}, {100 * 365 * day, "100 years"},
	} {
		if w := float64(u.d) / float64(span) * (chartX1 - chartX0); w <= 200 {
			best, label = w, u.label
		}
	}
	return best, label
}

// largestStrata lists the thickest layers at HEAD with their share.
func largestStrata(b *strings.Builder, res *analyze.Result, styles []LayerStyle, pal Palette) {
	rows := append([]LayerStyle(nil), styles...)
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Layer.TotalSurviving > rows[j].Layer.TotalSurviving })
	const x, top, step, limit = 1220.0, 418.0, 18.0, 14
	fmt.Fprintf(b, `<text x="%.0f" y="%.0f" font-family="Georgia, 'Times New Roman', serif" font-size="9" letter-spacing="1.9" fill="%s">LARGEST STRATA</text>`, x, top, pal.Accent.Hex())
	for i, st := range rows {
		if i >= limit || st.Layer.TotalSurviving == 0 {
			break
		}
		y := top + 10 + float64(i)*step
		share := 100 * float64(st.Layer.TotalSurviving) / float64(res.Stats.TotalSurviving)
		fmt.Fprintf(b, `<rect x="%.0f" y="%.0f" width="16" height="11" fill="%s"/><rect x="%.0f" y="%.0f" width="16" height="11" fill="url(#lith-%s)" opacity="0.9"/>`, x, y, st.Fill.Hex(), x, y, st.Lithology)
		fmt.Fprintf(b, `<text x="%.0f" y="%.0f" font-family="Georgia, 'Times New Roman', serif" font-size="9.5" fill="%s">%s</text>`, x+23, y+9, pal.Ink.Hex(), esc(clipMiddle(st.Layer.Label, 22)))
		fmt.Fprintf(b, `<text x="1386" y="%.0f" text-anchor="end" font-family="Georgia, 'Times New Roman', serif" font-size="9.5" fill="%s">%.1f%%</text>`, y+9, pal.Soft.Hex(), share)
	}
}

type fossilMark struct {
	x     float64
	y     float64
	tx    float64 // label centre
	tier  int
	kind  string
	label string
}

func fossils(b *strings.Builder, res *analyze.Result, g *Geom, pal Palette) []fossilMark {
	ink := pal.Ink.Hex()
	accent := pal.Accent.Hex()
	seen := make(map[int]bool)
	var marks []fossilMark
	add := func(ci int, kind, label string) {
		if ci < 0 || ci >= len(res.Commits) || seen[ci] || len(marks) >= 16 {
			return
		}
		x, ok := g.XForCommit(ci)
		if !ok {
			return
		}
		seen[ci] = true
		y := g.TopYAt(x) + 17
		if y > chartY1-12 {
			y = chartY1 - 12
		}
		if y < chartY0+12 {
			y = chartY0 + 12
		}
		marks = append(marks, fossilMark{x: x, y: y, kind: kind, label: label})
	}
	tags := res.Tags
	if len(tags) > 5 {
		stride := float64(len(tags)-1) / 4
		var picked []analyze.Tag
		for i := 0; i < 5; i++ {
			picked = append(picked, tags[int(math.Round(float64(i)*stride))])
		}
		tags = picked
	}
	for _, t := range tags {
		add(t.CommitIndex, "ammonite", t.Name)
	}
	for _, u := range res.Unconformities {
		add(u.CommitIndex, "trilobite", fmt.Sprintf("U%d", u.Index+1))
	}
	if len(res.Commits) > 0 {
		add(res.DisplayStart, "leaf", "first section")
		add(len(res.Commits)-1, "star", "HEAD")
	}
	maxAdded, maxCI := 0, -1
	for i := res.DisplayStart; i < len(res.Commits); i++ {
		if res.Commits[i].Added > maxAdded {
			maxAdded = res.Commits[i].Added
			maxCI = i
		}
	}
	if maxCI >= 0 {
		add(maxCI, "ammonite", "largest deposit")
	}
	sort.SliceStable(marks, func(i, j int) bool { return marks[i].x < marks[j].x })
	for i, m := range marks {
		color := accent
		if i%3 == 1 {
			color = ink
		}
		drawFossil(b, m.kind, m.x, m.y, color)
	}
	return marks
}

const (
	labelTiers  = 3
	labelLimit  = 22
	labelWidth  = 4.9 // generous average advance of the 9px label face
	labelTop    = 157.0
	labelStep   = 13.0
	labelMargin = 8.0
)

// placeLabels puts each label in the first tier where it overlaps nothing.
// Labels near the edges are moved inwards, and a label that fits nowhere is
// dropped; its fossil stays.
func placeLabels(marks []fossilMark) []fossilMark {
	var out []fossilMark
	var taken [labelTiers][][2]float64
	for _, rank := range []string{"leaf", "star", "ammonite", "trilobite"} {
		for _, m := range marks {
			if m.kind != rank {
				continue
			}
			m.label = clipLabel(m.label, labelLimit)
			half := float64(len([]rune(m.label)))*labelWidth/2 + labelMargin/2
			m.tx = math.Max(chartX0-30+half, math.Min(m.x, chartX1+12-half))
			m.tier = -1
			for tier := 0; tier < labelTiers && m.tier < 0; tier++ {
				free := true
				for _, span := range taken[tier] {
					free = free && (m.tx+half <= span[0] || m.tx-half >= span[1])
				}
				if free {
					m.tier = tier
				}
			}
			if m.tier < 0 {
				continue
			}
			taken[m.tier] = append(taken[m.tier], [2]float64{m.tx - half, m.tx + half})
			out = append(out, m)
		}
	}
	return out
}

func drawFossilLabels(b *strings.Builder, marks []fossilMark, pal Palette) {
	soft := pal.Soft.Hex()
	// Leaders first, then labels on a paper-coloured halo, so that a leader
	// passing a label in a lower tier does not cross its letters.
	for _, m := range marks {
		ly := labelTop + float64(m.tier)*labelStep
		fmt.Fprintf(b, `<path d="M%.1f %.1fV%.1f" stroke="%s" stroke-width="0.4" opacity="0.38"/>`, m.x, ly+3, m.y-7, soft)
	}
	for _, m := range marks {
		fmt.Fprintf(b, `<text x="%.1f" y="%.1f" text-anchor="middle" font-family="Georgia, 'Times New Roman', serif" font-size="9" fill="%s" stroke="%s" stroke-width="3" paint-order="stroke">%s</text>`,
			m.tx, labelTop+float64(m.tier)*labelStep, soft, pal.Paper.Hex(), esc(m.label))
	}
}

func drawFossil(b *strings.Builder, kind string, x, y float64, color string) {
	switch kind {
	case "ammonite":
		var pts []string
		for t := 0.0; t <= 6.2; t += 0.28 {
			r := 0.5 + t*1.05
			px := x + r*math.Cos(t)
			py := y + r*math.Sin(t)*0.82
			pts = append(pts, fmt.Sprintf("%.1f %.1f", px, py))
		}
		fmt.Fprintf(b, `<path d="M%s" fill="none" stroke="%s" stroke-width="0.85"/>`, strings.Join(pts, "L"), color)
		for k := 0; k < 5; k++ {
			a := float64(k)*1.1 + 0.4
			fmt.Fprintf(b, `<path d="M%.1f %.1fL%.1f %.1f" stroke="%s" stroke-width="0.45" opacity="0.7"/>`,
				x+math.Cos(a)*1.2, y+math.Sin(a)*1.0, x+math.Cos(a)*6.2, y+math.Sin(a)*5.1, color)
		}
	case "trilobite":
		fmt.Fprintf(b, `<ellipse cx="%.1f" cy="%.1f" rx="6.8" ry="3.9" fill="none" stroke="%s" stroke-width="0.8"/>`, x, y, color)
		for k := -4; k <= 4; k++ {
			fmt.Fprintf(b, `<path d="M%.1f %.1fV%.1f" stroke="%s" stroke-width="0.4" opacity="0.75"/>`, x+float64(k)*1.3, y-3.6, y+3.6, color)
		}
		fmt.Fprintf(b, `<path d="M%.1f %.1fL%.1f %.1fM%.1f %.1fL%.1f %.1f" stroke="%s" stroke-width="0.55"/>`, x-6.8, y, x-10, y-3, x+6.8, y, x+10, y-3, color)
	case "leaf":
		fmt.Fprintf(b, `<path d="M%.1f %.1fC%.1f %.1f %.1f %.1f %.1f %.1fC%.1f %.1f %.1f %.1f %.1f %.1fZ" fill="none" stroke="%s" stroke-width="0.8"/>`,
			x, y+6, x-5, y+2, x-5, y-4, x, y-8, x+5, y-4, x+5, y+2, x, y+6, color)
		fmt.Fprintf(b, `<path d="M%.1f %.1fV%.1f" stroke="%s" stroke-width="0.5"/>`, x, y+6, y-6, color)
	case "star":
		fmt.Fprintf(b, `<circle cx="%.1f" cy="%.1f" r="3.4" fill="none" stroke="%s" stroke-width="0.8"/>`, x, y, color)
		for k := 0; k < 8; k++ {
			a := float64(k) * math.Pi / 4
			fmt.Fprintf(b, `<path d="M%.1f %.1fL%.1f %.1f" stroke="%s" stroke-width="0.5"/>`,
				x+math.Cos(a)*5, y+math.Sin(a)*5, x+math.Cos(a)*7.5, y+math.Sin(a)*7.5, color)
		}
	}
}
