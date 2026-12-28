package main

import (
	"embed"
	"encoding/json"
	"errors"
	"image"
	"image/draw"
	"math"
	"sort"
	"strings"
	"unicode"
)

//go:embed templates.json
var tplFS embed.FS

const gw, gh = 12, 18

// Glyph ist ein zusammenhängendes helles Zeichen im Bild.
type Glyph struct{ X, Y, W, H, N int }

func (g Glyph) R() int      { return g.X + g.W }
func (g Glyph) B() int      { return g.Y + g.H }
func (g Glyph) CY() float64 { return float64(g.Y) + float64(g.H)/2 }

// Template ist eine gelernte Zeichenform; Set: n = Name, p = Preis, k = Gewicht.
type Template struct {
	C   string  `json:"c"`
	Set string  `json:"s"`
	A   float64 `json:"a"`
	Rel float64 `json:"r"`
	Low float64 `json:"l"`
	V   []byte  `json:"v"`
	Src string  `json:"q,omitempty"`
}

var templates []Template

func loadTemplates() {
	if b, err := tplFS.ReadFile("templates.json"); err == nil {
		_ = json.Unmarshal(b, &templates)
	}
}

type Img struct {
	W, H int
	RGB  []uint8
	Min  []uint8
}

func toImg(src image.Image) *Img {
	b := src.Bounds()
	r := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(r, r.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(r, r.Bounds(), src, b.Min, draw.Over)
	im := &Img{W: b.Dx(), H: b.Dy()}
	n := im.W * im.H
	im.RGB = make([]uint8, n*3)
	im.Min = make([]uint8, n)
	for i := 0; i < n; i++ {
		a, g, c := r.Pix[i*4], r.Pix[i*4+1], r.Pix[i*4+2]
		im.RGB[i*3], im.RGB[i*3+1], im.RGB[i*3+2] = a, g, c
		im.Min[i] = min(a, g, c)
	}
	return im
}

const whiteT = 218

func glyphs(im *Img) []Glyph {
	seen := make([]bool, len(im.Min))
	var out []Glyph
	stack := make([]int32, 0, 4096)
	for s := range im.Min {
		if seen[s] || im.Min[s] < whiteT {
			continue
		}
		seen[s] = true
		stack = append(stack[:0], int32(s))
		x0, y0, x1, y1, n := im.W, im.H, 0, 0, 0
		for len(stack) > 0 {
			p := int(stack[len(stack)-1])
			stack = stack[:len(stack)-1]
			x, y := p%im.W, p/im.W
			x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
			n++
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					nx, ny := x+dx, y+dy
					if nx < 0 || ny < 0 || nx >= im.W || ny >= im.H {
						continue
					}
					q := ny*im.W + nx
					if !seen[q] && im.Min[q] >= whiteT {
						seen[q] = true
						stack = append(stack, int32(q))
					}
				}
			}
		}
		if n >= 4 && y1-y0 < 200 && x1-x0 < 260 {
			out = append(out, Glyph{x0, y0, x1 - x0 + 1, y1 - y0 + 1, n})
		}
	}
	return out
}

func (im *Img) cover(x, y int) float64 {
	if x < 0 || y < 0 || x >= im.W || y >= im.H {
		return 0
	}
	v := (float64(im.Min[y*im.W+x]) - 185) / 60
	return math.Max(0, math.Min(1, v))
}

func (im *Img) feature(g Glyph) []byte {
	out := make([]byte, gw*gh)
	const ss = 4
	for j := 0; j < gh; j++ {
		for i := 0; i < gw; i++ {
			s := 0.0
			for b := 0; b < ss; b++ {
				for a := 0; a < ss; a++ {
					fx := float64(g.X) + (float64(i)+(float64(a)+.5)/ss)/gw*float64(g.W) - .5
					fy := float64(g.Y) + (float64(j)+(float64(b)+.5)/ss)/gh*float64(g.H) - .5
					x, y := int(math.Floor(fx)), int(math.Floor(fy))
					u, v := fx-float64(x), fy-float64(y)
					s += (1-u)*(1-v)*im.cover(x, y) + u*(1-v)*im.cover(x+1, y) + (1-u)*v*im.cover(x, y+1) + u*v*im.cover(x+1, y+1)
				}
			}
			out[j*gw+i] = byte(s / (ss * ss) * 255)
		}
	}
	return out
}

func corr(a, b []byte) float64 {
	var ma, mb float64
	for i := range a {
		ma += float64(a[i])
		mb += float64(b[i])
	}
	n := float64(len(a))
	ma, mb = ma/n, mb/n
	var ab, aa, bb float64
	for i := range a {
		x, y := float64(a[i])-ma, float64(b[i])-mb
		ab += x * y
		aa += x * x
		bb += y * y
	}
	if aa < 1 || bb < 1 {
		if aa < 1 && bb < 1 {
			return .9
		}
		return .3
	}
	return ab / math.Sqrt(aa*bb)
}

var skipSrc string // nur für den Selbsttest: Vorlagen aus diesem Bild ignorieren

// classify vergleicht ein Zeichen mit allen Vorlagen eines Satzes.
// rel = Höhe / Versalhöhe, low = Unterkante relativ zur Grundlinie; < -9 heißt: nicht prüfen.
func classify(im *Img, g Glyph, set string, rel, low float64) (string, float64) {
	f := im.feature(g)
	a := float64(g.W) / float64(g.H)
	best, bs := "?", -9.0
	for i := range templates {
		t := &templates[i]
		if t.Set != set || (skipSrc != "" && t.Src == skipSrc) {
			continue
		}
		da := math.Abs(math.Log(a / t.A))
		if da > .5 {
			continue
		}
		s := corr(f, t.V) - .35*da
		if rel > -9 {
			s -= .9*math.Abs(rel-t.Rel) + .9*math.Abs(low-t.Low)
		}
		if s > bs {
			best, bs = t.C, s
		}
	}
	return best, bs
}

// Karte ist das Ergebnis einer erkannten Item-Karte.
type Karte struct {
	Name       string  `json:"name"`
	Preis      int     `json:"preis"`
	Kg         int     `json:"kg"`
	Wertung    int     `json:"wertung"`
	Seltenheit string  `json:"seltenheit"`
	Sicher     float64 `json:"sicher"`
}

type anchor struct {
	im       *Img
	gs       []Glyph
	kgDigits []Glyph
	k, g     Glyph
	h        float64
	left     int
	price    []Glyph
	name     [][]Glyph
}

func findAnchors(im *Img) []*anchor {
	gs := glyphs(im)
	sort.Slice(gs, func(i, j int) bool { return gs[i].X < gs[j].X })
	var out []*anchor
	for _, k := range gs {
		if k.H < 9 || float64(k.W) > float64(k.H)*.8 || float64(k.W) < float64(k.H)*.35 {
			continue
		}
		if c, s := classify(im, k, "k", -99, 0); c != "k" || s < .72 {
			continue
		}
		H := float64(k.H)
		for _, g := range gs {
			if g.X <= k.X || float64(g.X-k.R()) > .45*H || math.Abs(float64(g.H-k.H)) > .22*H || float64(g.Y-k.Y) < .1*H || float64(g.Y-k.Y) > .6*H {
				continue
			}
			if c, s := classify(im, g, "k", -99, 0); c != "g" || s < .65 {
				continue
			}
			a := &anchor{im: im, gs: gs, k: k, g: g, h: H}
			x := k.X
			for i := len(gs) - 1; i >= 0; i-- {
				d := gs[i]
				if d.R() <= x+1 && float64(x-d.R()) < 1.1*H && math.Abs(float64(d.Y-k.Y)) < .25*H && math.Abs(float64(d.B()-k.B())) < .2*H && float64(d.W) < .85*H {
					a.kgDigits = append([]Glyph{d}, a.kgDigits...)
					x = d.X
				}
			}
			if len(a.kgDigits) == 0 || len(a.kgDigits) > 3 {
				continue
			}
			if a.findPrice() {
				a.findName()
				out = append(out, a)
			}
			break
		}
	}
	return out
}

func (a *anchor) findPrice() bool {
	H := a.h
	var row []Glyph
	for _, d := range a.gs {
		if float64(d.H) < 1.2*H || float64(d.H) > 1.75*H || float64(d.W) > .85*float64(d.H) {
			continue
		}
		if dy := float64(d.Y - a.k.Y); dy < 1.2*H || dy > 2.4*H {
			continue
		}
		if d.X < a.kgDigits[0].X-int(9*H) || float64(d.X) > float64(a.g.R())+5*H {
			continue
		}
		row = append(row, d)
	}
	if len(row) == 0 {
		return false
	}
	// zusammenhängende Kette, die am nächsten unter dem Gewicht liegt
	var best, cur []Glyph
	for i, d := range row {
		if i > 0 && (float64(d.X-row[i-1].R()) > .85*H || math.Abs(float64(d.Y-row[i-1].Y)) > .2*H) {
			if len(cur) > len(best) {
				best = cur
			}
			cur = nil
		}
		cur = append(cur, d)
	}
	if len(cur) > len(best) {
		best = cur
	}
	a.price = best
	a.left = best[0].X - int(2.6*H)
	return true
}

func (a *anchor) findName() {
	H := a.h
	y0, y1 := float64(a.k.Y)-8.2*H, float64(a.k.Y)-3.2*H
	var c []Glyph
	for _, d := range a.gs {
		if float64(d.Y) < y0 || float64(d.B()) > y1 || float64(d.H) > 2*H || float64(d.W) > 2.2*H {
			continue
		}
		if float64(d.X) < float64(a.left)-1.2*H || float64(d.X) > float64(a.left)+24*H {
			continue
		}
		c = append(c, d)
	}
	// Zeilen: Startzeichen links, dann nach rechts verketten
	used := map[Glyph]bool{}
	var starts []Glyph
	for _, d := range c {
		if float64(d.H) > .5*H && float64(d.X) < float64(a.left)+1.0*H {
			starts = append(starts, d)
		}
	}
	sort.Slice(starts, func(i, j int) bool { return starts[i].Y < starts[j].Y })
	for _, s := range starts {
		if used[s] {
			continue
		}
		cap := float64(s.H)
		line := []Glyph{s}
		used[s] = true
		r := s.R()
		for _, d := range c {
			if used[d] || d.X < s.X {
				continue
			}
			if float64(d.X-r) > 1.1*cap || float64(d.B()) > float64(s.B())+.42*cap || float64(d.Y) < float64(s.Y)-.35*cap || float64(d.H) > 1.45*cap {
				continue
			}
			line = append(line, d)
			used[d] = true
			r = max(r, d.R())
		}
		if len(line) >= 2 {
			a.name = append(a.name, line)
		}
	}
}

// joined fasst Punkte (i, j, Umlaute, Doppelpunkt) mit dem Grundzeichen zusammen.
type joined struct {
	G      Glyph
	Above  int
	Below  int
	OnlyPt bool
}

func join(line []Glyph) []joined {
	cap := float64(line[0].H)
	base := line[0].B()
	small := func(g Glyph) bool {
		return float64(g.H) < .32*cap && float64(g.W) < .32*cap
	}
	var out []joined
	var dots []Glyph
	for _, g := range line {
		if small(g) {
			dots = append(dots, g)
		} else {
			out = append(out, joined{G: g})
		}
	}
	var rest []Glyph
	for _, d := range dots {
		hit := false
		for i := range out {
			g := out[i].G
			mid := float64(d.X) + float64(d.W)/2
			if d.B() <= g.Y+1 && mid >= float64(g.X)-1.5 && mid <= float64(g.R())+1.5 {
				out[i].Above++
				hit = true
				break
			}
		}
		if !hit {
			rest = append(rest, d)
		}
	}
	for i := 0; i < len(rest); i++ {
		j := joined{G: rest[i], OnlyPt: true}
		if i+1 < len(rest) && math.Abs(float64(rest[i].X-rest[i+1].X)) < .15*cap {
			j.Above = 1
			i++
		} else if rest[i].B() < base-int(.3*cap) {
			continue
		}
		out = append(out, j)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].G.X < out[j].G.X })
	return out
}

func readName(a *anchor) (string, float64) {
	var lines []string
	worst := 1.0
	for _, l := range a.name {
		js := join(l)
		cap := float64(l[0].H)
		base := float64(l[0].B())
		var sb strings.Builder
		for i, j := range js {
			if i > 0 && float64(j.G.X-js[i-1].G.R()) > .36*cap {
				sb.WriteByte(' ')
			}
			if j.OnlyPt {
				if j.Above > 0 {
					sb.WriteByte(':')
				} else {
					sb.WriteByte('.')
				}
				continue
			}
			g := j.G
			c, s := classify(a.im, g, "n", float64(g.H)/cap, (float64(g.B())-base)/cap)
			if s < .3 {
				c = "?"
			}
			worst = math.Min(worst, s)
			if j.Above >= 2 {
				if u, ok := map[string]string{"a": "ä", "o": "ö", "u": "ü", "A": "Ä", "O": "Ö", "U": "Ü"}[c]; ok {
					c = u
				}
			} else if j.Above == 1 && c != "j" {
				c = "i"
			} else if c == "i" {
				c = "l"
			}
			sb.WriteString(c)
		}
		lines = append(lines, sb.String())
	}
	s := ""
	for _, l := range lines {
		if s != "" && !strings.HasSuffix(s, "-") {
			s += " "
		}
		s += l
	}
	return fixName(s), worst
}

func fixName(s string) string {
	r := []rune(s)
	for i, c := range r {
		start := i == 0 || r[i-1] == ' ' || r[i-1] == '-'
		if c == 'I' && !start {
			r[i] = 'l'
		} else if c == 'l' && start && i+1 < len(r) && r[i+1] != ' ' {
			r[i] = 'I'
		} else if !start && unicode.IsUpper(c) {
			r[i] = unicode.ToLower(c)
		}
	}
	return string(r)
}

func readDigits(im *Img, gs []Glyph, set string) (int, float64) {
	v, worst := 0, 1.0
	for _, g := range gs {
		c, s := classify(im, g, set, -99, 0)
		if len(c) != 1 || c[0] < '0' || c[0] > '9' {
			return 0, 0
		}
		v = v*10 + int(c[0]-'0')
		worst = math.Min(worst, s)
	}
	return v, worst
}

func hsv(r, g, b uint8) (h, s, v float64) {
	R, G, B := float64(r)/255, float64(g)/255, float64(b)/255
	mx, mn := math.Max(R, math.Max(G, B)), math.Min(R, math.Min(G, B))
	d := mx - mn
	v = mx
	if mx > 0 {
		s = d / mx
	}
	if d == 0 {
		return
	}
	switch mx {
	case R:
		h = math.Mod((G-B)/d+6, 6) * 60
	case G:
		h = ((B-R)/d + 2) * 60
	default:
		h = ((R-G)/d + 4) * 60
	}
	return
}

func median(v []float64) float64 {
	if len(v) == 0 {
		return -1
	}
	sort.Float64s(v)
	return v[len(v)/2]
}

func (a *anchor) rarity() string {
	im, H := a.im, a.h
	x0, x1 := a.g.R()+int(.9*H), a.g.R()+int(2.6*H)
	var hue []float64
	var sat []float64
	for _, f := range []float64{-3.2, -2.2, -1.2, 0, 1, 2, 2.8} {
		var hs, ss []float64
		yc := a.k.Y + int(f*H)
		for y := yc; y < yc+max(2, int(.3*H)); y++ {
			for x := x0; x < x1; x++ {
				if x < 0 || y < 0 || x >= im.W || y >= im.H {
					continue
				}
				i := (y*im.W + x) * 3
				h, s, v := hsv(im.RGB[i], im.RGB[i+1], im.RGB[i+2])
				if v < .35 {
					continue
				}
				hs = append(hs, h)
				ss = append(ss, s)
			}
		}
		if len(hs) > 3 {
			hue = append(hue, median(hs))
			sat = append(sat, median(ss))
		}
	}
	if len(hue) < 4 {
		return ""
	}
	lo, hi := hue[0], hue[len(hue)-1]
	h, s := median(append([]float64{}, hue...)), median(sat)
	switch {
	case s < .16:
		return "Grau"
	case lo > 210 && hi-lo > 28 && hi > 295:
		return "Prismana"
	case h >= 190 && h <= 232:
		return "Blau"
	case h > 262 && h < 312:
		return "Lila"
	case h >= 18 && h <= 55:
		return "Orange"
	case h >= 80 && h <= 165:
		return "Grün"
	}
	return ""
}

func (a *anchor) bars() int {
	im, H := a.im, a.h
	y := int(float64(a.k.Y) + .5*H)
	best := 0
	for dy := -int(.18 * H); dy <= int(.18*H); dy++ {
		n, run := 0, 0
		for x := max(0, a.kgDigits[0].X-int(7.2*H)); x < a.kgDigits[0].X; x++ {
			yy := y + dy
			if yy < 0 || yy >= im.H {
				break
			}
			i := (yy*im.W + x) * 3
			h, s, v := hsv(im.RGB[i], im.RGB[i+1], im.RGB[i+2])
			if h > 190 && h < 222 && s > .2 && s < .62 && v > .86 {
				run++
				if run == int(math.Max(3, .4*H)) {
					n++
				}
			} else {
				run = 0
			}
		}
		if n <= 5 {
			best = max(best, n)
		}
	}
	return best
}

// erkenne liest eine Item-Karte. Kleine Bilder werden bei Bedarf vergrößert und noch einmal gelesen.
func erkenne(src image.Image) (Karte, error) {
	im := toImg(src)
	k, h, err := lese(im)
	if (err != nil || h < 20) && im.W*im.H < 1500000 {
		if k2, _, e2 := lese(im.gross()); e2 == nil && (err != nil || k2.Sicher > k.Sicher) {
			return k2, nil
		}
	}
	return k, err
}

func (im *Img) gross() *Img {
	const f = 1.7
	o := &Img{W: int(float64(im.W) * f), H: int(float64(im.H) * f)}
	o.RGB, o.Min = make([]uint8, o.W*o.H*3), make([]uint8, o.W*o.H)
	for y := 0; y < o.H; y++ {
		fy := math.Max(0, (float64(y)+.5)/f-.5)
		y0 := min(int(fy), im.H-1)
		y1, v := min(y0+1, im.H-1), fy-float64(y0)
		for x := 0; x < o.W; x++ {
			fx := math.Max(0, (float64(x)+.5)/f-.5)
			x0 := min(int(fx), im.W-1)
			x1, u := min(x0+1, im.W-1), fx-float64(x0)
			p := y*o.W + x
			m := uint8(255)
			for c := 0; c < 3; c++ {
				g := func(a, b int) float64 { return float64(im.RGB[(b*im.W+a)*3+c]) }
				q := uint8((1-v)*((1-u)*g(x0, y0)+u*g(x1, y0)) + v*((1-u)*g(x0, y1)+u*g(x1, y1)) + .5)
				o.RGB[p*3+c] = q
				m = min(m, q)
			}
			o.Min[p] = m
		}
	}
	return o
}

func lese(im *Img) (Karte, float64, error) {
	height := 0.0
	var best Karte
	found := false
	for _, a := range findAnchors(im) {
		var k Karte
		var s1, s2, s3 float64
		k.Kg, s1 = readDigits(im, a.kgDigits, "k")
		k.Preis, s2 = readDigits(im, a.price, "p")
		if k.Kg <= 0 || k.Preis <= 0 {
			continue
		}
		k.Name, s3 = readName(a)
		k.Seltenheit = a.rarity()
		k.Wertung = a.bars()
		k.Sicher = math.Min(s1, math.Min(s2, s3))
		if !found || len(k.Name) > len(best.Name) {
			best, found, height = k, true, a.h
		}
	}
	if !found {
		return best, 0, errors.New("Auf dem Bild wurde keine Item-Karte mit Preis und Gewicht gefunden.")
	}
	return best, height, nil
}
