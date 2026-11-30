package render

import (
	"encoding/xml"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/VideoGameOutlaw/gitstrata/internal/analyze"
)

const (
	canvasW = 1440.0
	canvasH = 900.0

	chartX0 = 92.0
	chartX1 = 1024.0
	chartY0 = 196.0
	chartY1 = 684.0
)

// SVG renders a survey-sheet cross section. When interactive is true, layer
// groups and legend entries receive data attributes used by the HTML viewer.
func SVG(res *analyze.Result, theme string, interactive bool) (string, error) {
	pal := PaletteFor(theme)
	styles := StyleLayers(res, pal)
	samples := BuildSamples(res, 360)
	geom := NewGeom(samples, len(styles), res.MaxTotal(), chartX0, chartX1, chartY0, chartY1)

	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>`)
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="1440" height="900" viewBox="0 0 1440 900" class="gitstrata-svg" data-layers="%d" role="img" aria-labelledby="gs-title gs-desc">`, len(styles))
	fmt.Fprintf(&b, `<title id="gs-title">gitstrata: %s</title>`, esc(res.Repo.Name))
	fmt.Fprintf(&b, `<desc id="gs-desc">A geological cross section of surviving lines of code in %s, from %s to %s.</desc>`,
		esc(res.Repo.Name), res.FirstDisplayTime().Format("2 January 2006"), res.LastDisplayTime().Format("2 January 2006"))

	b.WriteString(`<defs>`)
	b.WriteString(paperDefs(pal))
	b.WriteString(patternDefs(pal))
	b.WriteString(`</defs>`)

	fmt.Fprintf(&b, `<rect width="1440" height="900" fill="%s"/>`, pal.Paper.Hex())
	fmt.Fprintf(&b, `<rect width="1440" height="900" fill="url(#gs-grain)"/>`)
	fmt.Fprintf(&b, `<rect width="1440" height="900" fill="url(#gs-vignette)"/>`)
	fmt.Fprintf(&b, `<rect x="36" y="36" width="1368" height="828" fill="url(#gs-laid)" opacity="0.35"/>`)
	border(&b, pal)
	titleBlock(&b, res, pal)
	chartFrame(&b, res, geom, styles, pal, interactive)
	sideColumn(&b, res, geom, styles, pal)
	summaryBlock(&b, res, pal)
	legend(&b, res, styles, pal, interactive)
	footer(&b, res, pal)
	b.WriteString(`</svg>`)
	b.WriteString("\n")
	return b.String(), nil
}

func esc(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func paperDefs(pal Palette) string {
	ink := pal.Ink.Hex()
	paper2 := pal.Paper2.Hex()
	return fmt.Sprintf(`<pattern id="gs-grain" width="17" height="13" patternUnits="userSpaceOnUse">
<circle cx="2.2" cy="3.1" r="0.38" fill="%s" opacity="%.3f"/>
<circle cx="9.4" cy="1.5" r="0.28" fill="%s" opacity="%.3f"/>
<circle cx="14.1" cy="8.2" r="0.33" fill="%s" opacity="%.3f"/>
<circle cx="5.3" cy="10.6" r="0.26" fill="%s" opacity="%.3f"/>
</pattern>
<radialGradient id="gs-vignette" cx="48%%" cy="42%%" r="72%%">
<stop offset="55%%" stop-color="%s" stop-opacity="0"/>
<stop offset="100%%" stop-color="%s" stop-opacity="0.55"/>
</radialGradient>
<pattern id="gs-laid" width="8" height="26" patternUnits="userSpaceOnUse">
<path d="M0 25.5H8" stroke="%s" stroke-width="0.35" opacity="0.12"/>
</pattern>`,
		ink, pal.PaperGrain, ink, pal.PaperGrain*0.8, ink, pal.PaperGrain*0.9, ink, pal.PaperGrain*0.7,
		pal.Paper2.Hex(), paper2, ink)
}

func patternDefs(pal Palette) string {
	stroke := pal.PatternInk.Hex()
	var b strings.Builder
	b.WriteString(fmt.Sprintf(`<pattern id="lith-limestone" width="26" height="16" patternUnits="userSpaceOnUse">
<path d="M0 8H26M0 16H26M8 0V8M20 8V16" fill="none" stroke="%s" stroke-width="0.55" opacity="0.52"/>
</pattern>`, stroke))
	b.WriteString(fmt.Sprintf(`<pattern id="lith-sandstone" width="18" height="14" patternUnits="userSpaceOnUse">
<circle cx="3.1" cy="3.2" r="0.65" fill="none" stroke="%s" stroke-width="0.5" opacity="0.52"/>
<circle cx="11.4" cy="9.1" r="0.48" fill="none" stroke="%s" stroke-width="0.45" opacity="0.48"/>
<circle cx="15.6" cy="4.2" r="0.38" fill="none" stroke="%s" stroke-width="0.45" opacity="0.45"/>
<circle cx="6.4" cy="12.1" r="0.55" fill="none" stroke="%s" stroke-width="0.45" opacity="0.42"/>
<circle cx="1.1" cy="8.4" r="0.3" fill="none" stroke="%s" stroke-width="0.4" opacity="0.4"/>
</pattern>`, stroke, stroke, stroke, stroke, stroke))
	b.WriteString(fmt.Sprintf(`<pattern id="lith-shale" width="22" height="12" patternUnits="userSpaceOnUse">
<path d="M1 2.5H9M14 2.5H20M3 7H6M10 7H21M1 10.5H7M13 10.5H18" fill="none" stroke="%s" stroke-width="0.55" opacity="0.5"/>
</pattern>`, stroke))
	b.WriteString(fmt.Sprintf(`<pattern id="lith-gravel" width="18" height="16" patternUnits="userSpaceOnUse">
<ellipse cx="4.5" cy="4.2" rx="2.3" ry="1.45" fill="none" stroke="%s" stroke-width="0.5" opacity="0.5"/>
<ellipse cx="12.4" cy="9.2" rx="1.8" ry="1.1" fill="none" stroke="%s" stroke-width="0.45" opacity="0.46"/>
<ellipse cx="15.2" cy="2.6" rx="1.2" ry="0.8" fill="none" stroke="%s" stroke-width="0.45" opacity="0.42"/>
<ellipse cx="5.6" cy="13.2" rx="1.1" ry="0.7" fill="none" stroke="%s" stroke-width="0.4" opacity="0.4"/>
</pattern>`, stroke, stroke, stroke, stroke))
	b.WriteString(fmt.Sprintf(`<pattern id="lith-coal" width="16" height="14" patternUnits="userSpaceOnUse">
<path d="M0 0L14 14M14 0L0 14M-4 7H20" fill="none" stroke="%s" stroke-width="0.45" opacity="0.55"/>
</pattern>`, stroke))
	b.WriteString(fmt.Sprintf(`<pattern id="lith-marl" width="18" height="14" patternUnits="userSpaceOnUse">
<circle cx="3.2" cy="3.4" r="0.45" fill="%s" opacity="0.4"/>
<circle cx="12.4" cy="8.6" r="0.38" fill="%s" opacity="0.35"/>
<path d="M6.2 11.2H11.4M13.6 2.1H16.5" stroke="%s" stroke-width="0.45" opacity="0.42"/>
</pattern>`, stroke, stroke, stroke))
	return b.String()
}

func border(b *strings.Builder, pal Palette) {
	ink := pal.Ink.Hex()
	rule := pal.Rule.Hex()
	fmt.Fprintf(b, `<rect x="28" y="28" width="1384" height="844" fill="none" stroke="%s" stroke-width="1.35"/>`, ink)
	fmt.Fprintf(b, `<rect x="34" y="34" width="1372" height="832" fill="none" stroke="%s" stroke-width="0.45"/>`, rule)
	fmt.Fprintf(b, `<path d="M44 44h16M44 44v16M1396 44h-16M1396 44v16M44 856h16M44 856v-16M1396 856h-16M1396 856v-16" stroke="%s" stroke-width="0.8"/>`, ink)
	fmt.Fprintf(b, `<path d="M706 34v10M706 856v10" stroke="%s" stroke-width="0.55"/>`, rule)
}

func titleBlock(b *strings.Builder, res *analyze.Result, pal Palette) {
	ink := pal.Ink.Hex()
	soft := pal.Soft.Hex()
	rule := pal.Rule.Hex()
	fmt.Fprintf(b, `<text x="56" y="58" font-family="Georgia, 'Times New Roman', serif" font-size="9.5" letter-spacing="2.6" fill="%s">GEOLOGICAL SURVEY OF A REPOSITORY · SHEET 1</text>`, soft)
	fmt.Fprintf(b, `<text x="54" y="105" font-family="Georgia, 'Times New Roman', serif" font-size="52" letter-spacing="8" fill="%s">GITSTRATA</text>`, ink)
	name := res.Repo.Name
	if len([]rune(name)) > 42 {
		name = string([]rune(name)[:41]) + "…"
	}
	fmt.Fprintf(b, `<text x="58" y="126" font-family="Georgia, 'Times New Roman', serif" font-size="10.5" letter-spacing="1.4" fill="%s">SURVIVING LINES OF CODE, DRAWN AS STRATA · %s</text>`, soft, esc(strings.ToUpper(name)))
	fmt.Fprintf(b, `<path d="M56 136H1396" stroke="%s" stroke-width="1.1"/>`, ink)
	fmt.Fprintf(b, `<path d="M56 140H1396" stroke="%s" stroke-width="0.4"/>`, rule)

	// Right-hand title block.
	bx, by, bw, bh := 1056.0, 44.0, 340.0, 82.0
	fmt.Fprintf(b, `<rect x="%.0f" y="%.0f" width="%.0f" height="%.0f" fill="none" stroke="%s" stroke-width="0.7"/>`, bx, by, bw, bh, rule)
	rows := []struct{ k, v string }{
		{"REPOSITORY", res.Repo.Name},
		{"HEAD", short(res.Repo.Head) + " · " + res.Repo.Branch},
		{"HISTORY", fmt.Sprintf("%s commits", fmtNum(len(res.Commits)))},
		{"INTERVAL", strings.ToUpper(res.Interval)},
	}
	for i, row := range rows {
		y := by + 17 + float64(i)*18
		fmt.Fprintf(b, `<text x="%.0f" y="%.0f" font-family="Georgia, 'Times New Roman', serif" font-size="7.2" letter-spacing="1.2" fill="%s">%s</text>`, bx+10, y, soft, row.k)
		v := row.v
		if len([]rune(v)) > 42 {
			v = string([]rune(v)[:41]) + "…"
		}
		fmt.Fprintf(b, `<text x="%.0f" y="%.0f" font-family="Georgia, 'Times New Roman', serif" font-size="8.6" fill="%s">%s</text>`, bx+104, y, ink, esc(v))
	}

}

func chartFrame(b *strings.Builder, res *analyze.Result, g *Geom, styles []LayerStyle, pal Palette, interactive bool) {
	ink := pal.Ink.Hex()
	soft := pal.Soft.Hex()
	rule := pal.Rule.Hex()
	accent := pal.Accent.Hex()

	// Chart panel.
	fmt.Fprintf(b, `<rect x="%.0f" y="%.0f" width="%.0f" height="%.0f" fill="%s" opacity="0.55"/>`, chartX0, chartY0, chartX1-chartX0, chartY1-chartY0, pal.Paper2.Hex())

	// Y axis and grid.
	maxTotal := g.Max
	step := niceStep(maxTotal, 5)
	if step < 1 {
		step = 1
	}
	for v := 0; v <= maxTotal; v += step {
		y := g.YForTotal(v)
		fmt.Fprintf(b, `<path d="M%.0f %.1fH%.0f" stroke="%s" stroke-width="0.4" stroke-dasharray="2 4" opacity="0.34"/>`, chartX0, y, chartX1, rule)
		fmt.Fprintf(b, `<path d="M%.0f %.1fH%.0f" stroke="%s" stroke-width="0.55"/>`, chartX0-5, y, chartX0, ink)
		fmt.Fprintf(b, `<text x="%.0f" y="%.1f" text-anchor="end" font-family="Georgia, 'Times New Roman', serif" font-size="8.5" fill="%s">%s</text>`, chartX0-9, y+3, soft, fmtNum(v))
	}
	fmt.Fprintf(b, `<text transform="translate(50 %.0f) rotate(-90)" text-anchor="middle" font-family="Georgia, 'Times New Roman', serif" font-size="8" letter-spacing="2" fill="%s">SURVIVING LINES</text>`, (chartY0+chartY1)/2, soft)

	first := res.FirstDisplayTime()
	last := res.LastDisplayTime()
	ticks := AxisTicks(first, last, 9, chartX0, chartX1)
	for _, t := range ticks {
		fmt.Fprintf(b, `<path d="M%.1f %.0fV%.0f" stroke="%s" stroke-width="0.35" opacity="0.22"/>`, t.X, chartY0, chartY1, rule)
		fmt.Fprintf(b, `<path d="M%.1f %.0fV%.0f" stroke="%s" stroke-width="0.55"/>`, t.X, chartY1, chartY1+5, ink)
		fmt.Fprintf(b, `<text x="%.1f" y="%.0f" text-anchor="middle" font-family="Georgia, 'Times New Roman', serif" font-size="8.2" fill="%s">%s</text>`, t.X, chartY1+18, soft, esc(t.Label))
	}
	fmt.Fprintf(b, `<path d="M%.0f %.0fH%.0fM%.0f %.0fV%.0fM%.0f %.0fV%.0f" stroke="%s" stroke-width="0.9"/>`, chartX0, chartY1, chartX1, chartX0, chartY0, chartY1, chartX1, chartY0, chartY1, ink)
	fmt.Fprintf(b, `<text x="%.0f" y="%.0f" text-anchor="end" font-family="Georgia, 'Times New Roman', serif" font-size="7.2" letter-spacing="2" fill="%s">TIME</text>`, chartX1, chartY1+34, soft)

	// Strata group. The inner clip is animated by the HTML viewer.
	fmt.Fprintf(b, `<defs><clipPath id="gs-chart-clip"><rect x="%.0f" y="%.0f" width="%.0f" height="%.0f"/></clipPath><clipPath id="gs-growth-clip"><rect id="gs-growth-rect" x="%.0f" y="%.0f" width="%.0f" height="%.0f"/></clipPath></defs>`,
		chartX0-4, chartY0-8, chartX1-chartX0+8, chartY1-chartY0+16,
		chartX0-4, chartY0-8, chartX1-chartX0+8, chartY1-chartY0+16)
	fmt.Fprintf(b, `<rect id="gs-hover-surface" x="%.0f" y="%.0f" width="%.0f" height="%.0f" fill="transparent" pointer-events="all"/>`, chartX0, chartY0, chartX1-chartX0, chartY1-chartY0)
	fmt.Fprintf(b, `<g clip-path="url(#gs-chart-clip)"><g id="gs-strata" clip-path="url(#gs-growth-clip)">`)

	for i, st := range styles {
		if layerMax(st.Layer.ID, g.Samples) == 0 {
			continue
		}
		d := areaPath(g, i)
		fmt.Fprintf(b, `<g class="stratum" data-layer="%d" data-label="%s">`, st.Layer.ID, esc(st.Layer.Label))
		fmt.Fprintf(b, `<path d="%s" fill="%s"/>`, d, st.Fill.Hex())
		fmt.Fprintf(b, `<path d="%s" fill="url(#lith-%s)" opacity="0.82"/>`, d, st.Lithology)
		b.WriteString(`</g>`)
	}
	for k := 0; k <= len(styles); k++ {
		op := 0.42
		w := 0.45
		if k == 0 {
			op = 0.7
			w = 0.9
		} else if k == len(styles) {
			op = 0.82
			w = 0.95
		}
		fmt.Fprintf(b, `<path class="contact" d="%s" fill="none" stroke="%s" stroke-width="%.2f" stroke-opacity="%.2f"/>`, contactPath(g, k), ink, w, op)
	}
	fmt.Fprintf(b, `<path d="%s" fill="none" stroke="%s" stroke-width="0.9" stroke-opacity="0.8"/>`, contactPath(g, len(styles)), ink)

	// Unconformities.
	for _, u := range res.Unconformities {
		x, ok := g.XForTime(u.Time)
		if !ok {
			continue
		}
		y0 := g.YForTotal(u.After)
		y1 := g.YForTotal(u.Before)
		if y1 < y0 {
			y0, y1 = y1, y0
		}
		if y1-y0 < 2 {
			y1 = y0 + 2
		}
		fmt.Fprintf(b, `<path d="%s" fill="none" stroke="%s" stroke-width="1.15" opacity="0.9"/>`, wavyVertical(x, y0, y1, u.Index), accent)
	}

	marks := fossils(b, res, g, pal)
	b.WriteString(`</g></g>`)
	drawFossilLabels(b, marks, pal)

	// Hover surface for the HTML viewer.
	fmt.Fprintf(b, `<g id="gs-hover" style="display:none"><path id="gs-hover-line" d="" stroke="%s" stroke-width="0.8" stroke-dasharray="2 3"/><rect id="gs-hover-box" x="0" y="0" width="184" height="88" rx="0" fill="%s" fill-opacity="0.96" stroke="%s" stroke-width="0.7"/><text id="gs-hover-title" x="0" y="0" font-family="Georgia, 'Times New Roman', serif" font-size="9" fill="%s"></text><g id="gs-hover-rows"></g></g>`, ink, pal.Paper.Hex(), ink, ink)
	_ = interactive
}

func layerMax(id int, samples []Sample) int {
	m := 0
	for _, s := range samples {
		if id >= 0 && id < len(s.Counts) && int(s.Counts[id]) > m {
			m = int(s.Counts[id])
		}
	}
	return m
}

func niceStep(max, target int) int {
	if max <= 0 {
		return 1
	}
	raw := float64(max) / float64(target)
	mag := math.Pow(10, math.Floor(math.Log10(raw)))
	for _, m := range []float64{1, 2, 5, 10} {
		if m*mag >= raw {
			return int(m * mag)
		}
	}
	return int(10 * mag)
}

func areaPath(g *Geom, k int) string {
	var b strings.Builder
	n := len(g.Samples)
	if n == 0 {
		return ""
	}
	fmt.Fprintf(&b, "M%.1f %.1f", g.X[0], g.Bounds[0][k])
	for i := 1; i < n; i++ {
		fmt.Fprintf(&b, "L%.1f %.1f", g.X[i], g.Bounds[i][k])
	}
	for i := n - 1; i >= 0; i-- {
		fmt.Fprintf(&b, "L%.1f %.1f", g.X[i], g.Bounds[i][k+1])
	}
	b.WriteString("Z")
	return b.String()
}

func contactPath(g *Geom, k int) string {
	var b strings.Builder
	n := len(g.Samples)
	if n == 0 {
		return ""
	}
	fmt.Fprintf(&b, "M%.1f %.1f", g.X[0], g.Bounds[0][k])
	for i := 1; i < n; i++ {
		fmt.Fprintf(&b, "L%.1f %.1f", g.X[i], g.Bounds[i][k])
	}
	return b.String()
}

func wavyVertical(x, y0, y1 float64, seed int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "M%.1f %.1f", x, y0)
	y := y0
	i := 0
	for y < y1 {
		step := 3.5
		if y+step > y1 {
			step = y1 - y
		}
		y += step
		dx := 1.8
		if (i+seed)%2 == 0 {
			dx = -1.8
		}
		fmt.Fprintf(&b, "L%.1f %.1f", x+dx, y)
		i++
	}
	return b.String()
}

type fossilMark struct {
	x     float64
	y     float64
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
		t := res.Commits[ci].Time
		x, ok := g.XForTime(t)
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
	for i := range marks {
		marks[i].tier = i % 3
	}
	for i, m := range marks {
		color := accent
		if i%3 == 1 {
			color = ink
		}
		drawFossil(b, m.kind, m.x, m.y, color)
	}
	return marks
}

func drawFossilLabels(b *strings.Builder, marks []fossilMark, pal Palette) {
	soft := pal.Soft.Hex()
	for _, m := range marks {
		label := m.label
		if len([]rune(label)) > 20 {
			label = string([]rune(label)[:19]) + "…"
		}
		ly := 154.0 + float64(m.tier)*14
		fmt.Fprintf(b, `<path d="M%.1f %.1fV%.1f" stroke="%s" stroke-width="0.4" opacity="0.38"/>`, m.x, ly+3, m.y-7, soft)
		fmt.Fprintf(b, `<text x="%.1f" y="%.1f" text-anchor="middle" font-family="Georgia, 'Times New Roman', serif" font-size="7" fill="%s">%s</text>`, m.x, ly, soft, esc(label))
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

func sideColumn(b *strings.Builder, res *analyze.Result, g *Geom, styles []LayerStyle, pal Palette) {
	ink := pal.Ink.Hex()
	soft := pal.Soft.Hex()
	rule := pal.Rule.Hex()
	accent := pal.Accent.Hex()

	x0, x1 := 1052.0, 1180.0
	fmt.Fprintf(b, `<text x="%.0f" y="%.0f" font-family="Georgia, 'Times New Roman', serif" font-size="7.2" letter-spacing="1.7" fill="%s">MEASURED SECTION</text>`, x0, chartY0-18, soft)
	fmt.Fprintf(b, `<text x="%.0f" y="%.0f" font-family="Georgia, 'Times New Roman', serif" font-size="7.2" fill="%s">%s lines at head</text>`, x0, chartY0-6, soft, fmtNum(res.Stats.TotalSurviving))
	fmt.Fprintf(b, `<rect x="%.0f" y="%.0f" width="%.0f" height="%.0f" fill="%s" opacity="0.4" stroke="%s" stroke-width="0.6"/>`, x0, chartY0, x1-x0, chartY1-chartY0, pal.Paper2.Hex(), rule)

	cum := 0
	lastYear := -1
	for _, st := range styles {
		h := st.Layer.TotalSurviving
		if h <= 0 {
			continue
		}
		yTop := g.YForTotal(cum + h)
		yBot := g.YForTotal(cum)
		// Age labels at calendar year boundaries.
		year := 0
		if res.Options.By == "period" {
			year = layerYear(st.Layer.Label)
		}
		if year > 0 && lastYear > 0 && year != lastYear {
			fmt.Fprintf(b, `<path d="M%.0f %.1fH%.0f" stroke="%s" stroke-width="0.5"/>`, x0, yBot, x1+4, ink)
			fmt.Fprintf(b, `<text x="%.0f" y="%.1f" font-family="Georgia, 'Times New Roman', serif" font-size="6.7" fill="%s">%d</text>`, x1+8, yBot+2.3, soft, lastYear)
		}
		if year > 0 {
			lastYear = year
		}
		fmt.Fprintf(b, `<g class="stratum-mini" data-layer="%d"><rect x="%.0f" y="%.1f" width="%.0f" height="%.1f" fill="%s"/><rect x="%.0f" y="%.1f" width="%.0f" height="%.1f" fill="url(#lith-%s)" opacity="0.82"/></g>`,
			st.Layer.ID, x0, yTop, x1-x0, yBot-yTop, st.Fill.Hex(), x0, yTop, x1-x0, yBot-yTop, st.Lithology)
		cum += h
	}
	// Present thickness marker.
	top := g.YForTotal(cum)
	fmt.Fprintf(b, `<path d="M%.0f %.1fH%.0f" stroke="%s" stroke-width="0.8" stroke-dasharray="3 3"/>`, x0-4, top, x1+2, accent)
	fmt.Fprintf(b, `<path d="M%.0f %.0fV%.0f" stroke="%s" stroke-width="0.65"/>`, x0-6, chartY0, chartY1, ink)
}

func layerYear(label string) int {
	if len(label) < 4 {
		return 0
	}
	y, err := strconv.Atoi(label[:4])
	if err != nil {
		return 0
	}
	return y
}

func summaryBlock(b *strings.Builder, res *analyze.Result, pal Palette) {
	ink := pal.Ink.Hex()
	soft := pal.Soft.Hex()
	accent := pal.Accent.Hex()
	x := 1220.0
	y := chartY0 + 14
	fmt.Fprintf(b, `<text x="%.0f" y="%.0f" font-family="Georgia, 'Times New Roman', serif" font-size="7.4" letter-spacing="1.9" fill="%s">SUMMARY</text>`, x, y-6, accent)
	y += 10
	rows := []struct{ k, v string }{
		{"SURVIVING", fmt.Sprintf("%s lines", fmtNum(res.Stats.TotalSurviving))},
		{"DEPOSITED", fmt.Sprintf("%s lines", fmtNum(res.Stats.TotalDeposited))},
		{"HALF-LIFE", halfLifeText(res.Stats.HalfLife)},
		{"OLDEST", oldestText(res.Stats.Oldest)},
		{"EROSION", erosionText(res.Stats.BiggestErosion)},
	}
	for _, row := range rows {
		fmt.Fprintf(b, `<text x="%.0f" y="%.0f" font-family="Georgia, 'Times New Roman', serif" font-size="6.8" letter-spacing="1.1" fill="%s">%s</text>`, x, y, soft, row.k)
		y += 12
		val := row.v
		if len([]rune(val)) > 30 {
			val = string([]rune(val)[:29]) + "…"
		}
		fmt.Fprintf(b, `<text x="%.0f" y="%.0f" font-family="Georgia, 'Times New Roman', serif" font-size="9" fill="%s">%s</text>`, x, y, ink, esc(val))
		y += 20
	}
	if res.Stats.HalfLife.IsCensored && res.Stats.HalfLife.Total > 0 {
		fmt.Fprintf(b, `<text x="%.0f" y="%.0f" font-family="Georgia, 'Times New Roman', serif" font-size="6.3" fill="%s">* lower bound: survival stayed above 50%%</text>`, x, y-4, soft)
	}
}

func halfLifeText(km analyze.KM) string {
	if km.Total == 0 {
		return "n/a"
	}
	if km.IsCensored {
		if km.AtLeastDays <= 0 {
			return "not reached"
		}
		return daysString(km.AtLeastDays, true)
	}
	return daysString(km.HalfLifeDays, false)
}

func oldestText(o *analyze.OldestLine) string {
	if o == nil {
		return "n/a"
	}
	p := o.Path
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		p = p[i+1:]
	}
	return fmt.Sprintf("%s:%d · %s", p, o.Line, o.Time.Format("2006-01-02"))
}

func erosionText(e *analyze.BiggestErosion) string {
	if e == nil {
		return "none"
	}
	return fmt.Sprintf("%s lines %s", fmtNum(e.Deleted), e.Time.Format("2006-01-02"))
}

func legend(b *strings.Builder, res *analyze.Result, styles []LayerStyle, pal Palette, interactive bool) {
	ink := pal.Ink.Hex()
	soft := pal.Soft.Hex()
	rule := pal.Rule.Hex()
	accent := pal.Accent.Hex()

	y := 758.0
	fmt.Fprintf(b, `<path d="M56 734H1396" stroke="%s" stroke-width="0.55"/>`, rule)
	fmt.Fprintf(b, `<text x="92" y="%.0f" font-family="Georgia, 'Times New Roman', serif" font-size="7.2" letter-spacing="1.8" fill="%s">LITHOLOGY</text>`, y, accent)
	for i, lith := range Lithologies {
		col := i % 3
		row := i / 3
		x := 92.0 + float64(col)*138
		yy := y + 12 + float64(row)*20
		fmt.Fprintf(b, `<rect x="%.0f" y="%.0f" width="26" height="13" fill="%s"/>`, x, yy, LithologyColor(lith.ID, pal).Hex())
		fmt.Fprintf(b, `<rect x="%.0f" y="%.0f" width="26" height="13" fill="url(#lith-%s)" opacity="0.9"/>`, x, yy, lith.ID)
		fmt.Fprintf(b, `<rect x="%.0f" y="%.0f" width="26" height="13" fill="none" stroke="%s" stroke-width="0.4"/>`, x, yy, rule)
		fmt.Fprintf(b, `<text x="%.0f" y="%.0f" font-family="Georgia, 'Times New Roman', serif" font-size="7.4" fill="%s">%s</text>`, x+32, yy+9, ink, lith.Label)
	}

	// Strata key.
	kx := 546.0
	fmt.Fprintf(b, `<text x="%.0f" y="%.0f" font-family="Georgia, 'Times New Roman', serif" font-size="7.2" letter-spacing="1.8" fill="%s">STRATA</text>`, kx, y, accent)
	if res.Options.By == "period" {
		if len(styles) == 0 {
			fmt.Fprintf(b, `<text x="%.0f" y="%.0f" font-family="Georgia, 'Times New Roman', serif" font-size="7" fill="%s">No text lines were found in the displayed history.</text>`, kx, y+18, soft)
		} else {
			n := 26
			w := 490.0 / float64(n)
			for i := 0; i < n; i++ {
				idx := 0
				if len(styles) > 1 {
					idx = int(math.Round(float64(i) * float64(len(styles)-1) / float64(n-1)))
				}
				if idx >= len(styles) {
					idx = len(styles) - 1
				}
				st := styles[idx]
				fmt.Fprintf(b, `<rect x="%.0f" y="%.0f" width="%.1f" height="14" fill="%s"/>`, kx+float64(i)*w, y+10, w+0.4, st.Fill.Hex())
				fmt.Fprintf(b, `<rect x="%.0f" y="%.0f" width="%.1f" height="14" fill="url(#lith-%s)" opacity="0.7"/>`, kx+float64(i)*w, y+10, w+0.4, st.Lithology)
			}
			fmt.Fprintf(b, `<rect x="%.0f" y="%.0f" width="490" height="14" fill="none" stroke="%s" stroke-width="0.5"/>`, kx, y+10, rule)
			fmt.Fprintf(b, `<text x="%.0f" y="%.0f" font-family="Georgia, 'Times New Roman', serif" font-size="6.6" fill="%s">OLDEST</text>`, kx, y+34, soft)
			fmt.Fprintf(b, `<text x="%.0f" y="%.0f" text-anchor="end" font-family="Georgia, 'Times New Roman', serif" font-size="6.6" fill="%s">YOUNGEST</text>`, kx+490, y+34, soft)
			fmt.Fprintf(b, `<text x="%.0f" y="%.0f" font-family="Georgia, 'Times New Roman', serif" font-size="6.6" fill="%s">Each band is one %s of deposits.</text>`, kx+145, y+34, soft, res.Interval)
		}
	} else {
		cols := 3
		maxShow := 12
		for i, st := range styles {
			if i >= maxShow {
				break
			}
			col := i % cols
			row := i / cols
			x := kx + float64(col)*164
			yy := y + 12 + float64(row)*15
			attr := ""
			if interactive {
				attr = fmt.Sprintf(` class="legend-item" data-layer="%d" tabindex="0" role="button" aria-label="Isolate %s"`, st.Layer.ID, esc(st.Layer.Label))
			}
			fmt.Fprintf(b, `<g%s>`, attr)
			fmt.Fprintf(b, `<rect x="%.0f" y="%.0f" width="14" height="10" fill="%s"/>`, x, yy, st.Fill.Hex())
			fmt.Fprintf(b, `<rect x="%.0f" y="%.0f" width="14" height="10" fill="url(#lith-%s)" opacity="0.9"/>`, x, yy, st.Lithology)
			fmt.Fprintf(b, `<rect x="%.0f" y="%.0f" width="14" height="10" fill="none" stroke="%s" stroke-width="0.35"/>`, x, yy, rule)
			label := st.Layer.Label
			if len([]rune(label)) > 20 {
				label = string([]rune(label)[:19]) + "…"
			}
			fmt.Fprintf(b, `<text x="%.0f" y="%.0f" font-family="Georgia, 'Times New Roman', serif" font-size="7.1" fill="%s">%s</text>`, x+20, yy+8, ink, esc(label))
			fmt.Fprintf(b, `</g>`)
		}
		if len(styles) > maxShow {
			fmt.Fprintf(b, `<text x="%.0f" y="%.0f" font-family="Georgia, 'Times New Roman', serif" font-size="6.8" fill="%s">+ %d more layers</text>`, kx, y+74, soft, len(styles)-maxShow)
		}
	}

	// Time scale bar.
	sx := 1090.0
	fmt.Fprintf(b, `<text x="%.0f" y="%.0f" font-family="Georgia, 'Times New Roman', serif" font-size="7.2" letter-spacing="1.8" fill="%s">SCALE</text>`, sx, y, accent)
	span := res.LastDisplayTime().Sub(res.FirstDisplayTime())
	years := pickScaleYears(span)
	bar := 0.0
	if span > 0 {
		bar = float64(time.Duration(years)*365*24*time.Hour) / float64(span) * (chartX1 - chartX0)
	}
	if bar > 240 {
		bar = 240
	}
	if bar < 30 {
		bar = 30
	}
	fmt.Fprintf(b, `<path d="M%.0f %.0fH%.0fM%.0f %.0fV%.0fM%.0f %.0fV%.0f" stroke="%s" stroke-width="0.8"/>`, sx, y+18, sx+bar, sx, y+13, y+23, sx+bar, y+13, y+23, ink)
	unit := "years"
	if years == 1 {
		unit = "year"
	}
	fmt.Fprintf(b, `<text x="%.0f" y="%.0f" text-anchor="middle" font-family="Georgia, 'Times New Roman', serif" font-size="7" fill="%s">%d %s</text>`, sx+bar/2, y+34, soft, years, unit)
	fmt.Fprintf(b, `<text x="%.0f" y="%.0f" font-family="Georgia, 'Times New Roman', serif" font-size="6.4" fill="%s">Horizontal: calendar time</text>`, sx, y+48, soft)
	fmt.Fprintf(b, `<text x="%.0f" y="%.0f" font-family="Georgia, 'Times New Roman', serif" font-size="6.4" fill="%s">Vertical: surviving lines</text>`, sx, y+58, soft)
}

func pickScaleYears(span time.Duration) int {
	years := span.Hours() / 24 / 365.25
	if years <= 0 {
		return 1
	}
	for _, n := range []int{1, 2, 5, 10, 20, 50, 100} {
		if float64(n) >= years*0.12 {
			return n
		}
	}
	return 100
}

func footer(b *strings.Builder, res *analyze.Result, pal Palette) {
	soft := pal.Soft.Hex()
	rule := pal.Rule.Hex()
	fmt.Fprintf(b, `<path d="M56 852H1396" stroke="%s" stroke-width="0.4"/>`, rule)
	fmt.Fprintf(b, `<text x="56" y="866" font-family="Georgia, 'Times New Roman', serif" font-size="6.6" letter-spacing="1.2" fill="%s">FIG. 1 · PREPARED FROM FIRST-PARENT HISTORY · %s COMMITS · %s SURVIVING LINES · %s</text>`,
		soft, fmtNum(len(res.Commits)), fmtNum(res.Stats.TotalSurviving), esc(strings.ToUpper(res.Repo.Name)))
	fmt.Fprintf(b, `<text x="1396" y="866" text-anchor="end" font-family="Georgia, 'Times New Roman', serif" font-size="6.6" letter-spacing="1.2" fill="%s">SHEET 1 OF 1 · AT %s</text>`, soft, res.LastDisplayTime().Format("2006-01-02"))
}

func short(h string) string {
	if len(h) > 8 {
		return h[:8]
	}
	return h
}
