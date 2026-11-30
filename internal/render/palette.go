package render

import (
	"fmt"
	"hash/fnv"
	"math"

	"github.com/VideoGameOutlaw/gitstrata/internal/analyze"
)

// RGB is a small colour helper, kept dependency free.
type RGB struct{ R, G, B uint8 }

// Hex returns #rrggbb.
func (c RGB) Hex() string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

// Mix blends toward o.
func (c RGB) Mix(o RGB, t float64) RGB {
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	return RGB{
		R: uint8(float64(c.R)*(1-t) + float64(o.R)*t),
		G: uint8(float64(c.G)*(1-t) + float64(o.G)*t),
		B: uint8(float64(c.B)*(1-t) + float64(o.B)*t),
	}
}

// Scale lightens (f > 1) or darkens (f < 1) a colour.
func (c RGB) Scale(f float64) RGB {
	return RGB{
		R: clampByte(float64(c.R) * f),
		G: clampByte(float64(c.G) * f),
		B: clampByte(float64(c.B) * f),
	}
}

func clampByte(v float64) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(math.Round(v))
}

func mustHex(s string) RGB {
	var r, g, b uint8
	if _, err := fmt.Sscanf(s, "#%02x%02x%02x", &r, &g, &b); err != nil {
		return RGB{128, 128, 128}
	}
	return RGB{r, g, b}
}

// Palette is the full colour scheme for one theme.
type Palette struct {
	Name       string
	Paper      RGB
	Paper2     RGB
	Ink        RGB
	Soft       RGB
	Rule       RGB
	Accent     RGB
	Basement   RGB
	Minerals   []RGB
	PatternInk RGB
	PaperGrain float64
}

// PaletteFor returns the art direction requested by --theme.
func PaletteFor(name string) Palette {
	switch name {
	case "night":
		return Palette{
			Name:       "night",
			Paper:      mustHex("#14181a"),
			Paper2:     mustHex("#1b2023"),
			Ink:        mustHex("#ddd4bd"),
			Soft:       mustHex("#a79f8a"),
			Rule:       mustHex("#4d514c"),
			Accent:     mustHex("#bd6a4c"),
			Basement:   mustHex("#5c594f"),
			Minerals:   parseAll("#c79a55", "#89a0a6", "#bd6a4c", "#9fa45f", "#b7ab90", "#6b665c", "#b9b092", "#8f8978", "#b7995f", "#8d958a", "#bd7d4a", "#9a7552"),
			PatternInk: mustHex("#ddd4bd"),
			PaperGrain: 0.018,
		}
	case "ink":
		return Palette{
			Name:       "ink",
			Paper:      mustHex("#f6f1e4"),
			Paper2:     mustHex("#ece5d3"),
			Ink:        mustHex("#191714"),
			Soft:       mustHex("#4f4a40"),
			Rule:       mustHex("#8d8573"),
			Accent:     mustHex("#6b2f22"),
			Basement:   mustHex("#8f897b"),
			Minerals:   parseAll("#d9d2c0", "#b9b2a1", "#9b9484", "#7e786a", "#c7bfab", "#5f5a50", "#aca595", "#ded7c6", "#c9c1ae", "#a9a292", "#b0a995", "#c3bba7"),
			PatternInk: mustHex("#191714"),
			PaperGrain: 0.03,
		}
	default:
		return Palette{
			Name:       "field",
			Paper:      mustHex("#efe5cf"),
			Paper2:     mustHex("#e6d9bd"),
			Ink:        mustHex("#2b2822"),
			Soft:       mustHex("#5f5849"),
			Rule:       mustHex("#9c8f74"),
			Accent:     mustHex("#9c4a2f"),
			Basement:   mustHex("#59605c"),
			Minerals:   parseAll("#b8863b", "#66747a", "#9c4a2f", "#7d8044", "#cfc2a4", "#45423a", "#a59c7f", "#d2c9b2", "#c7aa6d", "#7a8075", "#a9713f", "#7a5a3b"),
			PatternInk: mustHex("#2b2822"),
			PaperGrain: 0.028,
		}
	}
}

func parseAll(hexes ...string) []RGB {
	out := make([]RGB, len(hexes))
	for i, h := range hexes {
		out[i] = mustHex(h)
	}
	return out
}

// Lithology is one hand-drawn rock texture.
type Lithology struct {
	ID    string
	Label string
}

// Lithologies are the six textures used in the section.
var Lithologies = []Lithology{
	{"limestone", "Limestone"},
	{"sandstone", "Sandstone"},
	{"shale", "Shale"},
	{"gravel", "Gravel"},
	{"coal", "Coal"},
	{"marl", "Marl"},
}

// LayerStyle ties an analysed layer to a fill colour and a lithology pattern.
type LayerStyle struct {
	Layer     analyze.Layer
	Fill      RGB
	Lithology string
}

// StyleLayers assigns deterministic mineral colours and textures.
func StyleLayers(res *analyze.Result, pal Palette) []LayerStyle {
	styles := make([]LayerStyle, len(res.Layers))
	prevLith := ""
	for i, layer := range res.Layers {
		var fill RGB
		if layer.Kind == "basement" {
			fill = pal.Basement
		} else {
			base := pal.Minerals[i%len(pal.Minerals)]
			cycle := i / len(pal.Minerals)
			if cycle > 0 {
				f := 1.0 + 0.045*float64((cycle%5)-2)
				if pal.Name == "night" {
					f = 1.0
				}
				fill = base.Scale(f)
			} else {
				fill = base
			}
		}
		lith := ""
		if layer.Kind == "basement" {
			lith = "coal"
		} else if layer.Kind == "period" {
			lith = Lithologies[(i*5)%len(Lithologies)].ID
		} else {
			lith = Lithologies[hashInt(layer.Label)%len(Lithologies)].ID
		}
		if lith == prevLith {
			idx := 0
			for k, l := range Lithologies {
				if l.ID == lith {
					idx = k
					break
				}
			}
			lith = Lithologies[(idx+1)%len(Lithologies)].ID
		}
		prevLith = lith
		styles[i] = LayerStyle{Layer: layer, Fill: fill, Lithology: lith}
	}
	return styles
}

func hashInt(s string) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return int(h.Sum32() & 0x7fffffff)
}

// ThemeColor is the toolbar/browser colour for each theme.
func ThemeColor(name string) string {
	switch name {
	case "night":
		return "#14181a"
	default:
		return "#efe5cf"
	}
}

// LithologyColor returns a representative rock colour for a texture swatch.
func LithologyColor(lith string, pal Palette) RGB {
	switch pal.Name {
	case "night":
		switch lith {
		case "limestone":
			return mustHex("#8f8978")
		case "sandstone":
			return mustHex("#b7995f")
		case "shale":
			return mustHex("#8d958a")
		case "gravel":
			return mustHex("#a59c7f")
		case "coal":
			return mustHex("#5f5a50")
		default:
			return mustHex("#b9b092")
		}
	case "ink":
		switch lith {
		case "limestone":
			return mustHex("#ded7c6")
		case "sandstone":
			return mustHex("#c9c1ae")
		case "shale":
			return mustHex("#8f897b")
		case "gravel":
			return mustHex("#b0a995")
		case "coal":
			return mustHex("#4f4a40")
		default:
			return mustHex("#aca595")
		}
	default:
		switch lith {
		case "limestone":
			return mustHex("#cfc6ad")
		case "sandstone":
			return mustHex("#c9ad72")
		case "shale":
			return mustHex("#6f7c80")
		case "gravel":
			return mustHex("#8a8170")
		case "coal":
			return mustHex("#46413a")
		default:
			return mustHex("#a9a184")
		}
	}
}
