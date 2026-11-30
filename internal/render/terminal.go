package render

import (
	"fmt"
	"hash/fnv"
	"math"
	"sort"
	"strings"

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
	for x := 0; x < width; x++ {
		si := 0
		if width > 1 {
			si = int(math.Round(float64(x) * float64(len(res.Snapshots)-1) / float64(width-1)))
		}
		s := res.Snapshots[si]
		total := s.Total
		owner[x] = make([]int32, pixels)
		tex[x] = make([]float64, pixels)
		for p := 0; p < pixels; p++ {
			owner[x][p] = -1
			tex[x][p] = 1
			if total <= 0 {
				continue
			}
			fromBottom := (float64(pixels-p) - 0.5) / float64(pixels) * float64(total)
			cum := 0.0
			for k, c := range s.Counts {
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
			if owner[x][p] < 0 && len(s.Counts) > 0 {
				k := len(s.Counts) - 1
				owner[x][p] = int32(k)
				tex[x][p] = textureFactor(styles[k].Lithology, x, p)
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
	ticks := AxisTicks(res.FirstDisplayTime(), res.LastDisplayTime(), maxInt(2, width/13), 0, float64(width-1))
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
			continue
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
	b.WriteString(truncate(fmt.Sprintf("surviving %s lines · deposited %s · %s commits · %s layers",
		fmtNum(res.Stats.TotalSurviving), fmtNum(res.Stats.TotalDeposited), fmtNum(len(res.Commits)), fmtNum(len(res.Layers))), width))
	b.WriteByte('\n')
	b.WriteString(truncate(fmt.Sprintf("half-life %s · oldest %s", halfLifeText(res.Stats.HalfLife), oldestText(res.Stats.Oldest)), width))
	b.WriteByte('\n')
	b.WriteString(truncate("erosion "+erosionText(res.Stats.BiggestErosion)+" · Kaplan-Meier with right censoring", width))
	b.WriteByte('\n')
	return b.String(), nil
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
	}
	var entries []entry
	if res.Options.By == "period" {
		type yearAgg struct {
			year  int
			style LayerStyle
			best  int
			total int
		}
		byYear := make(map[int]*yearAgg)
		for _, st := range styles {
			y := layerYear(st.Layer.Label)
			if y == 0 {
				y = -1
			}
			a := byYear[y]
			if a == nil {
				a = &yearAgg{year: y, style: st, best: -1}
				byYear[y] = a
			}
			if st.Layer.TotalSurviving > a.best {
				a.best = st.Layer.TotalSurviving
				a.style = st
			}
			a.total += st.Layer.TotalSurviving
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
			entries = append(entries, entry{label: label, style: a.style, total: a.total})
		}
	} else {
		for _, st := range styles {
			entries = append(entries, entry{label: st.Layer.Label, style: st, total: st.Layer.TotalSurviving})
		}
		sort.SliceStable(entries, func(i, j int) bool { return entries[i].total > entries[j].total })
	}
	maxEntries := 10
	if len(entries) > maxEntries {
		entries = entries[:maxEntries]
	}
	// Two columns when there is room.
	cols := 1
	if width >= 64 {
		cols = 2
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
				fmt.Fprintf(&line, "[%s] ", layerGlyph(e.style.Layer.ID))
			}
			label := truncate(e.label, 18)
			fmt.Fprintf(&line, "%-18s %7s", label, fmtNum(e.total))
			if c < cols-1 {
				line.WriteString("   ")
			}
		}
		out = append(out, strings.TrimRight(line.String(), " "))
	}
	if len(styles) > maxEntries && res.Options.By != "period" {
		out = append(out, fmt.Sprintf("(%d more layers)", len(styles)-maxEntries))
	}
	return out
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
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
