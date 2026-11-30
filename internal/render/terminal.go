package render

import (
	"fmt"
	"hash/fnv"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/VideoGameOutlaw/gitstrata/internal/analyze"
)

// Terminal renders the section with truecolor half blocks, or with lithology
// glyphs when colour is disabled.
func Terminal(res *analyze.Result, theme string, width int, color bool) (string, error) {
	if width <= 0 {
		width = 100
	}
	if width < 24 {
		width = 24
	}
	if width > 240 {
		width = 240
	}
	if len(res.Snapshots) == 0 {
		return "", fmt.Errorf("nothing to draw")
	}
	pal := PaletteFor(theme)
	styles := StyleLayers(res, pal)

	var b strings.Builder
	title := fmt.Sprintf("GITSTRATA  %s  %s – %s", res.Repo.Name,
		res.FirstDisplayTime().Format("2006-01-02"), res.LastDisplayTime().Format("2006-01-02"))
	title = truncate(title, width)
	fmt.Fprintln(&b, title)
	fmt.Fprintln(&b, strings.Repeat("-", width))

	pixels := 30
	if !color {
		pixels = 20
	}
	// Pixel owner per column: -1 means paper.
	owner := make([][]int32, width)
	tex := make([][]float64, width)
	columns := timeColumns(res, width)
	maxTotal := res.MaxTotal()
	for x := 0; x < width; x++ {
		total := columns[x].total
		owner[x] = make([]int32, pixels)
		tex[x] = make([]float64, pixels)
		for p := 0; p < pixels; p++ {
			owner[x][p] = -1
			tex[x][p] = 1
			if total <= 0 {
				continue
			}
			fromBottom := (float64(pixels-p) - 0.5) / float64(pixels) * float64(maxTotal)
			if fromBottom >= float64(total) {
				continue // above the surface
			}
			cum := 0.0
			for k, c := range columns[x].counts {
				if fromBottom < cum+float64(c) {
					owner[x][p] = int32(k)
					lith := ""
					if int(k) < len(styles) {
						lith = styles[k].Lithology
					}
					tex[x][p] = textureFactor(lith, x, p)
					break
				}
				cum += float64(c)
			}
		}
	}

	if color {
		for row := 0; row < pixels/2; row++ {
			var line strings.Builder
			for x := 0; x < width; x++ {
				top := pixelColor(owner[x][row*2], tex[x][row*2], styles, pal)
				bottom := pixelColor(owner[x][row*2+1], tex[x][row*2+1], styles, pal)
				fmt.Fprintf(&line, "\x1b[38;2;%d;%d;%dm\x1b[48;2;%d;%d;%dm▀",
					top.R, top.G, top.B, bottom.R, bottom.G, bottom.B)
			}
			line.WriteString("\x1b[0m")
			b.WriteString(line.String())
			b.WriteByte('\n')
		}
	} else {
		for row := 0; row < pixels; row++ {
			var line strings.Builder
			for x := 0; x < width; x++ {
				k := owner[x][row]
				if k < 0 || int(k) >= len(styles) {
					line.WriteByte(' ')
					continue
				}
				line.WriteString(layerGlyph(int(k)))
			}
			b.WriteString(strings.TrimRight(line.String(), " "))
			b.WriteByte('\n')
		}
	}

	// Time axis.
	fmt.Fprintln(&b, strings.Repeat("-", width))
	ticks := AxisTicks(res.FirstDisplayTime(), res.LastDisplayTime(), max(2, width/13), 0, float64(width-1))
	labelLine := make([]rune, width)
	for i := range labelLine {
		labelLine[i] = ' '
	}
	lastEnd := -1
	for _, t := range ticks {
		label := t.Label
		start := int(math.Round(t.X)) - len([]rune(label))/2
		if start < 0 {
			start = 0
		}
		if start <= lastEnd+1 {
			continue
		}
		if start+len([]rune(label)) > width {
			start = width - len([]rune(label))
			if start <= lastEnd+1 {
				continue
			}
		}
		for i, r := range []rune(label) {
			labelLine[start+i] = r
		}
		lastEnd = start + len([]rune(label)) - 1
	}
	b.WriteString(strings.TrimRight(string(labelLine), " "))
	b.WriteByte('\n')

	// Legend + stats.
	for _, line := range legendLines(res, styles, width, color) {
		b.WriteString(line)
		b.WriteByte('\n')
	}
	b.WriteByte('\n')
	b.WriteString(truncate(fmt.Sprintf("surviving %s · deposited %s · %s · %s",
		plural(res.Stats.TotalSurviving, "line"), fmtNum(res.Stats.TotalDeposited), plural(len(res.Commits), "commit"), plural(len(res.Layers), "layer")), width))
	b.WriteByte('\n')
	b.WriteString(truncate(fmt.Sprintf("half-life %s · oldest %s", halfLifeText(res.Stats.HalfLife), oldestText(res.Stats.Oldest)), width))
	b.WriteByte('\n')
	erosion := "erosion " + erosionText(res.Stats.BiggestErosion)
	if long := erosion + " · Kaplan-Meier with right censoring"; len([]rune(long)) <= width {
		erosion = long
	}
	b.WriteString(truncate(erosion, width))
	b.WriteByte('\n')
	return b.String(), nil
}

type column struct {
	total  int
	counts []int32
}

// timeColumns samples the section at evenly spaced dates, so that a column and
// the axis label below it stand for the same time.
func timeColumns(res *analyze.Result, width int) []column {
	first, last := res.FirstDisplayTime(), res.LastDisplayTime()
	span := last.Sub(first)
	idx := make([]int, width)
	at := 0
	for x := range idx {
		t := last
		if span > 0 && x < width-1 {
			t = first.Add(time.Duration(float64(span) * float64(x) / float64(width-1)))
		}
		for at+1 < len(res.Snapshots) && !res.Snapshots[at+1].Time.After(t) {
			at++
		}
		idx[x] = at
	}
	counts := res.CountsAt(idx)
	out := make([]column, width)
	for x, i := range idx {
		out[x] = column{total: res.Snapshots[i].Total, counts: counts[x]}
	}
	return out
}

func pixelColor(owner int32, factor float64, styles []LayerStyle, pal Palette) RGB {
	if owner < 0 || int(owner) >= len(styles) {
		return pal.Paper
	}
	return styles[owner].Fill.Scale(factor)
}

func textureFactor(lith string, x, p int) float64 {
	h := fnv.New32a()
	_, _ = fmt.Fprintf(h, "%s:%d:%d", lith, x, p)
	v := float64(h.Sum32()%1000) / 1000.0
	switch lith {
	case "sandstone":
		return 0.94 + v*0.10
	case "gravel":
		return 0.91 + v*0.14
	case "shale":
		if p%3 == 0 {
			return 0.95
		}
		return 1.015
	case "limestone":
		if (x/6+p/2)%2 == 0 {
			return 1.025
		}
		return 0.985
	case "coal":
		return 0.93 + v*0.08
	case "marl":
		if (x+p)%3 == 0 {
			return 1.025
		}
		return 0.99
	}
	return 1
}

const layerGlyphs = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz@#$%&*+=<>αβγδεζηθικλμνξοπρστυφχψωΑΒΓΔΕΖΗΘΙΚΛΜΝΞΟΠΡΣΤΥΦΧΨΩ"

var layerGlyphRunes = []rune(layerGlyphs)

// layerGlyph gives each layer a distinct printable character when colour is
// disabled. The set holds 120 characters, matching the usual layer range.
func layerGlyph(id int) string {
	if id < 0 {
		return " "
	}
	return string(layerGlyphRunes[id%len(layerGlyphRunes)])
}

func legendLines(res *analyze.Result, styles []LayerStyle, width int, color bool) []string {
	type entry struct {
		label string
		style LayerStyle
		total int
		first int // layers of a period group
		last  int
	}
	var entries []entry
	if res.Options.By == "period" {
		type yearAgg struct {
			year  int
			style LayerStyle
			best  int
			total int
			first int
			last  int
		}
		byYear := make(map[int]*yearAgg)
		for _, st := range styles {
			y := layerYear(st.Layer.Label)
			if y == 0 {
				y = -1
			}
			a := byYear[y]
			if a == nil {
				a = &yearAgg{year: y, style: st, best: -1, first: st.Layer.ID}
				byYear[y] = a
			}
			if st.Layer.TotalSurviving > a.best {
				a.best = st.Layer.TotalSurviving
				a.style = st
			}
			a.total += st.Layer.TotalSurviving
			a.last = st.Layer.ID
		}
		var years []int
		for y := range byYear {
			years = append(years, y)
		}
		sort.Ints(years)
		for _, y := range years {
			a := byYear[y]
			if a.total <= 0 {
				continue
			}
			label := fmt.Sprintf("%d", a.year)
			if a.year < 0 {
				label = "basement"
			}
			entries = append(entries, entry{label: label, style: a.style, total: a.total, first: a.first, last: a.last})
		}
	} else {
		for _, st := range styles {
			entries = append(entries, entry{label: st.Layer.Label, style: st, total: st.Layer.TotalSurviving})
		}
		sort.SliceStable(entries, func(i, j int) bool { return entries[i].total > entries[j].total })
	}
	// One column per 36 cells, at most eight rows.
	cols := max(1, min(width/36, 4))
	maxEntries, hidden := cols*8, 0
	if len(entries) > maxEntries {
		hidden = len(entries) - maxEntries
		if res.Options.By == "period" {
			entries = entries[hidden:] // keep the latest years
		} else {
			entries = entries[:maxEntries]
		}
	}
	perCol := (len(entries) + cols - 1) / cols
	var out []string
	for row := 0; row < perCol; row++ {
		var line strings.Builder
		for c := 0; c < cols; c++ {
			i := c*perCol + row
			if i >= len(entries) {
				continue
			}
			e := entries[i]
			if color {
				fmt.Fprintf(&line, "\x1b[38;2;%d;%d;%dm██\x1b[0m ", e.style.Fill.R, e.style.Fill.G, e.style.Fill.B)
			} else {
				glyph := layerGlyph(e.style.Layer.ID)
				if e.last > e.first {
					glyph = layerGlyph(e.first) + "-" + layerGlyph(e.last)
				}
				fmt.Fprintf(&line, "%-5s ", "["+glyph+"]")
			}
			label := clipMiddle(e.label, 18)
			fmt.Fprintf(&line, "%-18s %7s", label, fmtNum(e.total))
			if c < cols-1 {
				line.WriteString("   ")
			}
		}
		out = append(out, strings.TrimRight(line.String(), " "))
	}
	if hidden > 0 && res.Options.By == "period" {
		out = append(out, "("+plural(hidden, "earlier year")+" not listed)")
	} else if hidden > 0 {
		out = append(out, "("+plural(hidden, "smaller layer")+" not listed)")
	}
	return out
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if n <= 1 {
		return string(r[:n])
	}
	return string(r[:n-1]) + "…"
}
