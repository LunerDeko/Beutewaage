package main

import (
	"math"
	"sort"
	"strconv"
)

// Feld ist ein aufgedecktes Item im Raster beim Durchsuchen.
type Feld struct {
	Preis, Kg  int
	Seltenheit string
	X, Y, H, R int
	Sicher     float64
}

// leseFelder findet alle Felder mit "n kg" und dem Preis direkt darunter.
func leseFelder(im *Img) []Feld { return leseAlle(im, false) }

// leseAlle liefert auf Wunsch auch Felder ohne Preis (Tresor), dort ist Preis 0.
func leseAlle(im *Img, ohnePreis bool) []Feld {
	gs := glyphs(im)
	sort.Slice(gs, func(i, j int) bool { return gs[i].X < gs[j].X })
	var out []Feld
	for _, k := range gs {
		if k.H < 9 || float64(k.W) > float64(k.H)*.85 || float64(k.W) < float64(k.H)*.35 {
			continue
		}
		if c, s := classify(im, k, "k", -99, 0); c != "k" || s < .65 {
			continue
		}
		H := float64(k.H)
		for _, g := range gs {
			if g.X <= k.X || float64(g.X-k.R()) > .45*H || math.Abs(float64(g.H-k.H)) > .25*H || float64(g.Y-k.Y) < .1*H || float64(g.Y-k.Y) > .6*H {
				continue
			}
			if c, s := classify(im, g, "k", -99, 0); c != "g" || s < .55 {
				continue
			}
			var kd, pd []Glyph
			x := k.X
			for i := len(gs) - 1; i >= 0; i-- {
				d := gs[i]
				if d.R() <= x+1 && float64(x-d.R()) < 1.1*H && math.Abs(float64(d.Y-k.Y)) < .25*H && math.Abs(float64(d.B()-k.B())) < .25*H && float64(d.W) < .85*H {
					kd = append([]Glyph{d}, kd...)
					x = d.X
				}
			}
			// Preis: gleich hohe Zeichen, rund 1,6 Zeichenhöhen darunter, im selben Feld
			for _, d := range gs {
				dy := (d.CY() - k.CY()) / H
				if dy > 1.1 && dy < 2.4 && float64(d.H) > .65*H && float64(d.H) < 1.25*H && float64(d.W) < .85*float64(d.H) && float64(d.X) > float64(g.R())-5.2*H && float64(d.R()) < float64(g.R())+.6*H {
					pd = append(pd, d)
				}
			}
			if len(kd) == 0 || len(pd) == 0 && !ohnePreis {
				continue
			}
			f := Feld{X: k.X, Y: k.Y, H: k.H, R: g.R()}
			var a, b float64
			f.Kg, a = readDigits(im, kd, "k")
			b = 1
			if len(pd) > 0 {
				f.Preis, b = readDigits(im, pd, "p")
			}
			f.Sicher = math.Min(a, b)
			f.Seltenheit = streifen(im, k, g)
			if f.Kg > 0 && (f.Preis > 0 || ohnePreis && len(pd) == 0) {
				out = append(out, f)
			}
			break
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if d := out[i].Y - out[j].Y; d < -out[i].H || d > out[i].H {
			return d < 0
		}
		return out[i].X < out[j].X
	})
	return out
}

// streifen liest die Seltenheit aus dem farbigen Streifen am unteren Rand des Feldes.
func streifen(im *Img, k, g Glyph) string {
	H := float64(k.H)
	var hs, ss, vs []float64
	for y := k.B() + int(math.Round(.45*H)); y <= k.B()+int(.6*H); y++ {
		for x := g.R() - int(5.4*H); x < g.R()-int(.4*H); x++ {
			if x < 0 || y >= im.H || x >= im.W {
				continue
			}
			i := (y*im.W + x) * 3
			h, s, v := hsv(im.RGB[i], im.RGB[i+1], im.RGB[i+2])
			hs, ss, vs = append(hs, h), append(ss, s), append(vs, v)
		}
	}
	if len(hs) < 8 {
		return ""
	}
	h, s, v := median(hs), median(ss), median(vs)
	lo, hi := hs[len(hs)/10], hs[len(hs)*9/10]
	switch {
	case v > .8 && lo > 170 && hi < 335 && hi-lo > 25:
		return "Prismana"
	case v > .7 && s < .2:
		return "Grau"
	case s < .3 || v < .6:
		return ""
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

// rucksack liest die Anzeige "17/18" über dem eigenen Inventar.
// rechts und unten sind die Kanten der Anzeige; links darunter liegt der Tresor.
func rucksack(src *Img) (hat, platz, rechts, unten int, ok bool) {
	im := &Img{W: src.W * 9 / 20, H: src.H * 3 / 5}
	im.Min = make([]uint8, im.W*im.H)
	for y := 0; y < im.H; y++ {
		for x := 0; x < im.W; x++ {
			i := (y*src.W + x) * 3
			m := int(min(src.RGB[i], src.RGB[i+1], src.RGB[i+2])) // bei vollem Rucksack ist die Zahl rot
			im.Min[y*im.W+x] = uint8(max(0, min(255, (225-m)*255/108)))
		}
	}
	gh, gp := 0, 0
	gs := glyphs(im)
	sort.Slice(gs, func(i, j int) bool { return gs[i].X < gs[j].X })
	for _, s := range gs {
		h := float64(s.H)
		if s.H < 9 || s.H > 60 || float64(s.W) > .75*h || float64(s.W) < .22*h || !schraeg(im, s) {
			continue
		}
		reihe := func(dir int) (n int, z string) {
			x := s.X
			if dir > 0 {
				x = s.R()
			}
			for n < 3 {
				var best *Glyph
				for i := range gs {
					g := &gs[i]
					d := g.X - x
					if dir < 0 {
						d = x - g.R()
					}
					if *g == s || float64(d) < -.2*h || float64(d) > .32*h || math.Abs(float64(g.H-s.H)) > .22*h || math.Abs(g.CY()-s.CY()) > .15*h {
						continue
					}
					if (dir > 0 && g.X <= s.X) || (dir < 0 && g.X >= s.X) {
						continue
					}
					if best == nil || dir > 0 && g.X < best.X || dir < 0 && g.X > best.X {
						best = g
					}
				}
				if best == nil {
					return
				}
				c, q := classify(im, *best, "k", -99, 0)
				if q < .6 || c < "0" || c > "9" {
					return 9, ""
				}
				if dir > 0 {
					z += c
					x = best.R()
				} else {
					z = c + z
					x = best.X
				}
				n++
			}
			return
		}
		n1, a := reihe(-1)
		n2, b := reihe(1)
		if n1 < 1 || n1 > 2 || n2 < 1 || n2 > 2 {
			continue
		}
		hat, _ = strconv.Atoi(a)
		platz, _ = strconv.Atoi(b)
		if platz >= 4 && hat <= platz {
			// Der Tresor hat dieselbe Anzeige, aber mit "kg" dahinter.
			kg := false
			for _, g := range gs {
				if d := float64(g.X - s.R()); d > h*.8 && d < h*3 && math.Abs(float64(g.B()-s.B())) < .3*h && math.Abs(float64(g.H-s.H)) < .35*h {
					if c, q := classify(im, g, "k", -99, 0); c == "k" && q > .6 {
						kg = true
					}
				}
			}
			if !kg && (!ok || s.B() < unten) {
				rechts, unten, ok = s.R()+2*s.H, s.B(), true
				gh, gp = hat, platz
			}
		}
	}
	return gh, gp, rechts, unten, ok
}

// schraeg erkennt den Schrägstrich: oben rechts und unten links gefüllt, die anderen Ecken leer.
func schraeg(im *Img, g Glyph) bool {
	f := im.feature(g)
	q := func(x0, x1, y0, y1 int) (s int) {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				s += int(f[y*gw+x])
			}
		}
		return s / ((x1 - x0) * (y1 - y0))
	}
	return q(8, 12, 0, 4) > 90 && q(0, 4, 14, 18) > 90 && q(0, 5, 0, 7) < 40 && q(7, 12, 11, 18) < 40
}
