package render

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/VideoGameOutlaw/gitstrata/internal/analyze"
)

type htmlLayer struct {
	ID        int    `json:"id"`
	Label     string `json:"label"`
	Color     string `json:"color"`
	Lithology string `json:"lithology"`
}

type htmlSample struct {
	X      float64 `json:"x"`
	Date   string  `json:"date"`
	Total  int     `json:"total"`
	Counts []int32 `json:"counts"`
}

type htmlData struct {
	Layers  []htmlLayer  `json:"layers"`
	Samples []htmlSample `json:"samples"`
	X0      float64      `json:"x0"`
	X1      float64      `json:"x1"`
	Y0      float64      `json:"y0"`
	Y1      float64      `json:"y1"`
	Ink     string       `json:"ink"`
	Soft    string       `json:"soft"`
	Paper   string       `json:"paper"`
}

// HTML renders a self-contained interactive viewer with no external requests.
func HTML(res *analyze.Result, theme string) (string, error) {
	svg, err := SVG(res, theme, true)
	if err != nil {
		return "", err
	}
	if i := strings.Index(svg, "?>"); i >= 0 {
		svg = strings.TrimLeft(svg[i+2:], "\n")
	}
	pal := PaletteFor(theme)
	styles := StyleLayers(res, pal)
	samples := BuildSamples(res, 360)
	geom := NewGeom(samples, len(styles), res.MaxTotal(), chartX0, chartX1, chartY0, chartY1)

	data := htmlData{
		X0: chartX0, X1: chartX1, Y0: chartY0, Y1: chartY1,
		Ink: pal.Ink.Hex(), Soft: pal.Soft.Hex(), Paper: pal.Paper.Hex(),
	}
	for _, st := range styles {
		data.Layers = append(data.Layers, htmlLayer{
			ID: st.Layer.ID, Label: st.Layer.Label, Color: st.Fill.Hex(), Lithology: st.Lithology,
		})
	}
	for i, s := range samples {
		data.Samples = append(data.Samples, htmlSample{
			X: geom.X[i], Date: s.Time.Format("2006-01-02"), Total: s.Total, Counts: s.Counts,
		})
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return "", err
	}
	jsonText := string(raw) // json.Marshal escapes "<"

	var opt strings.Builder
	opt.WriteString(`<option value="">All strata</option>`)
	for _, l := range res.Layers {
		fmt.Fprintf(&opt, `<option value="%d">%s · %s lines</option>`, l.ID, esc(l.Label), fmtNum(l.TotalSurviving))
	}

	title := fmt.Sprintf("gitstrata · %s", res.Repo.Name)
	desc := fmt.Sprintf("Interactive geological section of %d surviving lines of code in %s, %s to %s.",
		res.Stats.TotalSurviving, res.Repo.Name, res.FirstDisplayTime().Format("2 January 2006"), res.LastDisplayTime().Format("2 January 2006"))
	footerNote := fmt.Sprintf("gitstrata %s · first-parent history · Kaplan-Meier half-life %s · oldest %s",
		Version, halfLifeText(res.Stats.HalfLife), oldestText(res.Stats.Oldest))

	favicon := "data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 32 32'%3E%3Crect width='32' height='32' fill='%23efe5cf'/%3E%3Cpath d='M0 21h32v6H0z' fill='%23b8863b'/%3E%3Cpath d='M0 14h32v6H0z' fill='%2366747a'/%3E%3Cpath d='M0 7h32v6H0z' fill='%239c4a2f'/%3E%3C/svg%3E"

	var b strings.Builder
	b.WriteString("<!doctype html>\n")
	b.WriteString(`<html lang="en">` + "\n<head>\n")
	b.WriteString(`<meta charset="utf-8">` + "\n")
	b.WriteString(`<meta name="viewport" content="width=device-width, initial-scale=1">` + "\n")
	fmt.Fprintf(&b, "<title>%s</title>\n", esc(title))
	fmt.Fprintf(&b, `<meta name="description" content="%s">`+"\n", esc(desc))
	fmt.Fprintf(&b, `<meta name="theme-color" content="%s">`+"\n", pal.Paper.Hex())
	fmt.Fprintf(&b, `<link rel="icon" href="%s">`+"\n", favicon)
	fmt.Fprintf(&b, `<style>%s</style>`+"\n", htmlCSS(pal))
	b.WriteString("</head>\n<body>\n")
	b.WriteString(`<div class="app">` + "\n")
	b.WriteString(`<header class="bar">` + "\n")
	b.WriteString(`<div class="brand"><span class="mark">GITSTRATA</span>`)
	fmt.Fprintf(&b, `<span class="repo">%s · %s · %s</span></div>`+"\n", esc(res.Repo.Name), plural(len(res.Commits), "commit"), plural(len(res.Layers), "layer"))
	b.WriteString(`<div class="controls" role="group" aria-label="Section controls">` + "\n")
	b.WriteString(`<label for="layer-select">Isolate</label>`)
	fmt.Fprintf(&b, `<select id="layer-select">%s</select>`+"\n", opt.String())
	b.WriteString(`<button id="replay" type="button">Replay deposit</button>` + "\n")
	b.WriteString(`<button id="reset" type="button">Reset</button>` + "\n")
	b.WriteString(`</div></header>` + "\n")
	b.WriteString(`<main class="sheet" id="sheet">` + "\n")
	b.WriteString(svg)
	b.WriteString(`</main>` + "\n")
	b.WriteString(`<output id="gs-live" class="sr" aria-live="polite"></output>` + "\n")
	fmt.Fprintf(&b, `<p class="note">%s</p>`+"\n", esc(footerNote))
	b.WriteString(`<p class="hint">On a narrow screen the sheet pans horizontally.</p>` + "\n")
	b.WriteString(`</div>` + "\n")
	fmt.Fprintf(&b, `<script id="gs-data" type="application/json">%s</script>`+"\n", jsonText)
	b.WriteString(`<script>`)
	b.WriteString(htmlJS)
	b.WriteString(`</script>` + "\n")
	b.WriteString("</body>\n</html>\n")
	return b.String(), nil
}

func htmlCSS(pal Palette) string {
	return fmt.Sprintf(`
:root{--paper:%s;--paper2:%s;--ink:%s;--soft:%s;--rule:%s;--accent:%s}
*{box-sizing:border-box}
html,body{margin:0;padding:0;background:var(--paper);color:var(--ink)}
body{font-family:Georgia,"Times New Roman",serif;line-height:1.4}
.app{max-width:1500px;margin:0 auto;padding:14px 18px 22px}
.bar{display:flex;align-items:flex-end;justify-content:space-between;gap:14px;flex-wrap:wrap;border-bottom:1px solid var(--rule);padding-bottom:9px}
.brand{display:flex;align-items:baseline;gap:14px;flex-wrap:wrap}
.mark{font-size:22px;letter-spacing:5px}
.repo{font-size:12px;letter-spacing:1.5px;text-transform:uppercase;color:var(--soft)}
.controls{display:flex;align-items:center;gap:8px;flex-wrap:wrap;font-size:12px;letter-spacing:.09em;text-transform:uppercase}
select,button{font:inherit;letter-spacing:.06em;color:var(--ink);background:transparent;border:1px solid var(--rule);padding:6px 8px;border-radius:0;cursor:pointer}
select{max-width:250px;text-transform:none;letter-spacing:0}
button:hover,select:hover{background:var(--paper2)}
button:active{transform:translateY(1px)}
select:focus-visible,button:focus-visible,.gitstrata-svg:focus-visible{outline:2px solid var(--accent);outline-offset:2px}
.sheet{margin-top:10px;width:100%%}
.sheet svg{display:block;width:100%%;height:auto}
.stratum{cursor:pointer}
.legend-item{cursor:pointer}
.legend-item:focus-visible{outline:2px solid var(--accent);outline-offset:2px}
.sr{position:absolute;width:1px;height:1px;overflow:hidden;clip-path:inset(50%%);white-space:nowrap}
.note{margin:10px 0 0;font-size:12px;letter-spacing:.05em;color:var(--soft)}
.hint{display:none;margin:4px 0 0;font-size:12px;color:var(--soft)}
@media (max-width:900px){.app{padding:10px 10px 16px}.sheet{overflow-x:auto;overscroll-behavior-x:contain}.sheet svg{min-width:860px}.hint{display:block}}
@media (max-width:560px){.mark{font-size:18px;letter-spacing:4px}.repo{display:none}.controls{width:100%%;justify-content:flex-start}select{max-width:190px}}
@media (prefers-reduced-motion: reduce){*{transition:none!important;animation:none!important}}
`, pal.Paper.Hex(), pal.Paper2.Hex(), pal.Ink.Hex(), pal.Soft.Hex(), pal.Rule.Hex(), pal.Accent.Hex())
}

const htmlJS = `
(function(){
  "use strict";
  var data = JSON.parse(document.getElementById("gs-data").textContent);
  var svg = document.querySelector(".gitstrata-svg");
  var sel = document.getElementById("layer-select");
  var reset = document.getElementById("reset");
  var replay = document.getElementById("replay");
  var line = document.getElementById("gs-hover-line");
  var box = document.getElementById("gs-hover-box");
  var title = document.getElementById("gs-hover-title");
  var rows = document.getElementById("gs-hover-rows");
  var ns = "http://www.w3.org/2000/svg";
  var rowEls = [];
  var isolated = null;

  function fmt(n){ return Number(n).toLocaleString("en-US"); }

  function ensureRows(n){
    while(rowEls.length < n){
      var t = document.createElementNS(ns,"text");
      t.setAttribute("font-family","Georgia, 'Times New Roman', serif");
      t.setAttribute("font-size","9.5");
      t.setAttribute("fill", data.ink);
      rows.appendChild(t);
      rowEls.push(t);
    }
    for(var i=0;i<rowEls.length;i++){ rowEls[i].style.display = i<n ? "" : "none"; }
  }

  function nearest(x){
    var lo=0, hi=data.samples.length-1;
    while(lo<hi){
      var mid=(lo+hi)>>1;
      if(data.samples[mid].x < x){ lo=mid+1; } else { hi=mid; }
    }
    if(lo>0 && Math.abs(data.samples[lo-1].x-x) < Math.abs(data.samples[lo].x-x)){ lo--; }
    return lo;
  }

  function showHover(x){
    if(!data.samples.length){ return; }
    var i = nearest(x);
    var s = data.samples[i];
    var xp = s.x;
    line.setAttribute("d","M"+xp+" "+data.y0+"V"+data.y1);
    var ranked = [];
    for(var k=0;k<s.counts.length;k++){ if(s.counts[k]>0){ ranked.push({i:k,c:s.counts[k]}); } }
    ranked.sort(function(a,b){ return b.c-a.c; });
    ranked = ranked.slice(0,4);
    var h = 24 + ranked.length*13;
    var bx = xp+12;
    if(bx+196 > data.x1){ bx = xp-204; }
    if(bx < data.x0){ bx = data.x0+4; }
    var by = data.y0+10;
    box.setAttribute("x",bx); box.setAttribute("y",by); box.setAttribute("width","192"); box.setAttribute("height",h);
    title.setAttribute("x",bx+8); title.setAttribute("y",by+14);
    title.textContent = s.date + " · " + fmt(s.total) + " lines";
    ensureRows(ranked.length);
    for(var r=0;r<ranked.length;r++){
      var layer = data.layers[ranked[r].i];
      var label = layer ? layer.label : ("Layer "+ranked[r].i);
      if(label.length>26){ label = label.slice(0,25)+"…"; }
      rowEls[r].setAttribute("x",bx+8);
      rowEls[r].setAttribute("y",by+29+r*13);
      rowEls[r].textContent = label + "  " + fmt(ranked[r].c);
    }
    document.getElementById("gs-hover").style.display = "";
  }

  function hideHover(){ document.getElementById("gs-hover").style.display = "none"; }

  function point(evt){
    var p = svg.createSVGPoint();
    p.x = evt.clientX; p.y = evt.clientY;
    return p.matrixTransform(svg.getScreenCTM().inverse());
  }

  svg.addEventListener("pointermove", function(evt){
    var p = point(evt);
    if(p.x < data.x0 || p.x > data.x1 || p.y < data.y0 || p.y > data.y1){ hideHover(); return; }
    showHover(p.x);
  });
  svg.addEventListener("pointerleave", hideHover);

  function applyIsolate(){
    var groups = svg.querySelectorAll(".stratum, .stratum-mini");
    for(var i=0;i<groups.length;i++){
      var g = groups[i];
      g.style.opacity = (isolated===null || Number(g.getAttribute("data-layer"))===isolated) ? "1" : "0.08";
    }
    var items = svg.querySelectorAll(".legend-item");
    for(var j=0;j<items.length;j++){
      items[j].setAttribute("aria-pressed", isolated!==null && Number(items[j].getAttribute("data-layer"))===isolated ? "true" : "false");
    }
    sel.value = isolated===null ? "" : String(isolated);
  }

  function setIsolate(id, writeHash){
    if(id!==null){
      if(typeof id !== "number" || !isFinite(id) || data.layers.length===0){ id = null; }
      else { id = Math.max(0, Math.min(data.layers.length-1, id)); }
    }
    isolated = id;
    applyIsolate();
    if(writeHash !== false){
      var h = id===null ? "" : "#layer=" + id;
      try { history.replaceState(null, "", location.pathname + location.search + h); }
      catch(e){ location.hash = h; }
    }
  }

  sel.addEventListener("change", function(){
    if(sel.value === ""){ setIsolate(null); return; }
    var id = parseInt(sel.value,10);
    setIsolate(isFinite(id) ? id : null);
  });
  reset.addEventListener("click", function(){ setIsolate(null); });

  function stratumClick(evt){
    var g = evt.currentTarget;
    var id = Number(g.getAttribute("data-layer"));
    setIsolate(isolated===id ? null : id);
  }
  var groups = svg.querySelectorAll(".stratum, .legend-item");
  for(var i=0;i<groups.length;i++){
    groups[i].addEventListener("click", stratumClick);
  }
  for(var k=0;k<groups.length;k++){
    groups[k].addEventListener("keydown", function(evt){
      if(evt.key==="Enter" || evt.key===" "){ evt.preventDefault(); stratumClick(evt); }
    });
  }

  var live = document.getElementById("gs-live");
  function announce(){
    var s = data.samples[kbIndex], top = 0;
    for(var k=1;k<s.counts.length;k++){ if(s.counts[k]>s.counts[top]){ top=k; } }
    live.textContent = title.textContent + (data.layers[top] ? ", mostly " + data.layers[top].label : "");
  }
  var kbIndex = -1;
  svg.setAttribute("tabindex","0");
  svg.addEventListener("keydown", function(evt){
    if(!data.samples.length){ return; }
    if(evt.key==="ArrowRight" || evt.key==="ArrowLeft"){
      evt.preventDefault();
      kbIndex = Math.max(0, Math.min(data.samples.length-1, kbIndex + (evt.key==="ArrowRight"?1:-1)));
      showHover(data.samples[kbIndex].x); announce();
    } else if(evt.key==="Home"){
      evt.preventDefault(); kbIndex=0; showHover(data.samples[0].x); announce();
    } else if(evt.key==="End"){
      evt.preventDefault(); kbIndex=data.samples.length-1; showHover(data.samples[kbIndex].x); announce();
    } else if(evt.key==="Escape"){
      hideHover();
    }
  });
  svg.addEventListener("blur", hideHover);

  function prefersReduced(){
    return window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  }
  var growthRect = document.getElementById("gs-growth-rect");
  var fullWidth = growthRect ? parseFloat(growthRect.getAttribute("width")) : 0;
  var replayToken = 0;
  function finishLater(token){
    if(token !== replayToken){ return; }
    if(document.hidden){ setTimeout(function(){ finishLater(token); }, 1000); return; }
    growthRect.setAttribute("width", String(fullWidth));
  }
  function replayGrowth(){
    if(!growthRect || !fullWidth){ return; }
    var token = ++replayToken;
    if(prefersReduced()){ growthRect.setAttribute("width", String(fullWidth)); return; }
    var start = null;
    growthRect.setAttribute("width","0");
    function frame(now){
      if(token !== replayToken){ return; }
      if(start===null){ start = now; }
      var t = Math.min(1, (now-start)/2400);
      var eased = t<0.5 ? 2*t*t : 1-Math.pow(-2*t+2,2)/2;
      growthRect.setAttribute("width", String(fullWidth*eased));
      if(t<1){ requestAnimationFrame(frame); }
      else { growthRect.setAttribute("width", String(fullWidth)); }
    }
    requestAnimationFrame(frame);
    setTimeout(function(){ finishLater(token); }, 3600);
  }
  replay.addEventListener("click", replayGrowth);

  function fromHash(){
    var m = /^#layer=(\d+)$/.exec(location.hash);
    if(!m){ setIsolate(null, false); return; }
    var id = parseInt(m[1],10);
    if(!isFinite(id)){ setIsolate(null, false); return; }
    setIsolate(id, false);
  }
  window.addEventListener("hashchange", fromHash);
  fromHash();
})();
`
