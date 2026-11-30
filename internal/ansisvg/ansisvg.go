// Package ansisvg converts the terminal renderer's truecolor output into a
// standalone SVG for the documentation images.
package ansisvg

import (
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

type cell struct {
	r     rune
	fg    string
	bg    string
	hasFg bool
	hasBg bool
}

// Options controls the terminal illustration.
type Options struct {
	Title  string
	CellW  float64
	LineH  float64
	Pad    float64
	FontSz float64
}

// Render converts ANSI text to SVG.
func Render(text string, opts Options) string {
	if opts.CellW == 0 {
		opts.CellW = 8.4
	}
	if opts.LineH == 0 {
		opts.LineH = 16.5
	}
	if opts.Pad == 0 {
		opts.Pad = 18
	}
	if opts.FontSz == 0 {
		opts.FontSz = 12.5
	}
	lines := parse(text)
	cols := 0
	for _, line := range lines {
		if len(line) > cols {
			cols = len(line)
		}
	}
	width := float64(cols)*opts.CellW + opts.Pad*2
	header := 28.0
	height := float64(len(lines))*opts.LineH + opts.Pad*2 + header

	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%.0f" height="%.0f" viewBox="0 0 %.0f %.0f">`, width, height, width, height)
	b.WriteString(`<rect width="100%" height="100%" fill="#0c0e0f"/>`)
	fmt.Fprintf(&b, `<rect x="0.5" y="0.5" width="%.1f" height="%.1f" rx="8" fill="#101314" stroke="#343a39"/>`, width-1, height-1)
	fmt.Fprintf(&b, `<path d="M0.5 28.5H%.1f" stroke="#2d3332"/>`, width-1)
	fmt.Fprintf(&b, `<circle cx="16" cy="14.5" r="3.2" fill="#9c4a2f"/><circle cx="27" cy="14.5" r="3.2" fill="#b8863b"/><circle cx="38" cy="14.5" r="3.2" fill="#66747a"/>`)
	title := opts.Title
	if title == "" {
		title = "gitstrata · terminal"
	}
	fmt.Fprintf(&b, `<text x="52" y="18.5" font-family="Menlo, Consolas, monospace" font-size="10" letter-spacing="0.6" fill="#8f978f">%s</text>`, escape(title))

	for row, line := range lines {
		y := opts.Pad + header + float64(row)*opts.LineH
		for col, c := range line {
			x := opts.Pad + float64(col)*opts.CellW
			bg := c.bg
			if !c.hasBg {
				bg = ""
			}
			fg := c.fg
			if !c.hasFg {
				fg = "#ddd4bd"
			}
			switch c.r {
			case '▀':
				fmt.Fprintf(&b, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" fill="%s"/>`, x, y, opts.CellW, opts.LineH/2, fg)
				if bg != "" {
					fmt.Fprintf(&b, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" fill="%s"/>`, x, y+opts.LineH/2, opts.CellW, opts.LineH/2, bg)
				}
			case '█':
				fmt.Fprintf(&b, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" fill="%s"/>`, x, y, opts.CellW, opts.LineH, fg)
			case ' ':
				if bg != "" {
					fmt.Fprintf(&b, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" fill="%s"/>`, x, y, opts.CellW, opts.LineH, bg)
				}
			default:
				if bg != "" {
					fmt.Fprintf(&b, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" fill="%s"/>`, x, y, opts.CellW, opts.LineH, bg)
				}
				fmt.Fprintf(&b, `<text x="%.1f" y="%.1f" font-family="Menlo, Consolas, monospace" font-size="%.1f" fill="%s">%s</text>`,
					x, y+opts.LineH*0.76, opts.FontSz, fg, escape(string(c.r)))
			}
		}
	}
	b.WriteString(`</svg>` + "\n")
	return b.String()
}

func parse(text string) [][]cell {
	raw := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	out := make([][]cell, len(raw))
	for i, line := range raw {
		var fg, bg string
		var hasFg, hasBg bool
		row := make([]cell, 0, len(line))
		for j := 0; j < len(line); {
			if line[j] == 0x1b && j+1 < len(line) && line[j+1] == '[' {
				k := j + 2
				for k < len(line) && line[k] != 'm' {
					k++
				}
				if k < len(line) {
					codes := strings.Split(line[j+2:k], ";")
					fg, bg, hasFg, hasBg = applySGR(codes, fg, bg, hasFg, hasBg)
					j = k + 1
					continue
				}
			}
			r, size := utf8.DecodeRuneInString(line[j:])
			if size <= 0 {
				size = 1
			}
			row = append(row, cell{r: r, fg: fg, bg: bg, hasFg: hasFg, hasBg: hasBg})
			j += size
		}
		out[i] = row
	}
	return out
}

func applySGR(codes []string, fg, bg string, hasFg, hasBg bool) (string, string, bool, bool) {
	for i := 0; i < len(codes); i++ {
		n, _ := strconv.Atoi(codes[i])
		switch n {
		case 0:
			fg, bg, hasFg, hasBg = "", "", false, false
		case 38:
			if i+4 < len(codes) && codes[i+1] == "2" {
				fg = rgb(codes[i+2], codes[i+3], codes[i+4])
				hasFg = true
				i += 4
			}
		case 48:
			if i+4 < len(codes) && codes[i+1] == "2" {
				bg = rgb(codes[i+2], codes[i+3], codes[i+4])
				hasBg = true
				i += 4
			}
		case 39:
			fg, hasFg = "", false
		case 49:
			bg, hasBg = "", false
		}
	}
	return fg, bg, hasFg, hasBg
}

func rgb(r, g, b string) string {
	ri, _ := strconv.Atoi(r)
	gi, _ := strconv.Atoi(g)
	bi, _ := strconv.Atoi(b)
	return fmt.Sprintf("#%02x%02x%02x", clamp(ri), clamp(gi), clamp(bi))
}

func clamp(v int) int {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return v
}

func escape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}
