package main

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"time"
)

// Warnung bei den täglichen Aufträgen: Liegt eine gesuchte Belohnung in einem Angebot,
// wird die Karte umrandet. Klicks werden nie abgefangen oder ausgelöst.

var ton = spieleTon // in Tests ersetzbar

type kachel struct {
	x, y, s int // linke obere Ecke und Seitenlänge
	farbe   string
	kris    bool
	muster  []byte
}

type auftrag struct{ ks []kachel }

func (im *Img) px(x, y int) (int, int, int) {
	if x < 0 || y < 0 || x >= im.W || y >= im.H {
		return 255, 255, 255
	}
	i := (y*im.W + x) * 3
	return int(im.RGB[i]), int(im.RGB[i+1]), int(im.RGB[i+2])
}

func (im *Img) dunkel(x, y int) bool {
	r, g, b := im.px(x, y)
	return abs(r-61) < 14 && abs(g-61) < 14 && abs(b-80) < 14
}

// leseAuftraege sucht Reihen aus vier Belohnungsfeldern mit dem Senden-Knopf darunter.
// hoehe ist die Höhe des ganzen Bildschirms.
func leseAuftraege(im *Img, hoehe int) (out []auftrag) {
	sMin, sMax := float64(hoehe)*.045, float64(hoehe)*.085
	var ks []kachel
	for y := 4; y < im.H-int(sMax); y += 3 {
		for x := 0; x < im.W; {
			if !im.dunkel(x, y) {
				x += 4
				continue
			}
			a, b := x, x
			for a > 0 && im.dunkel(a-1, y) {
				a--
			}
			for b < im.W-1 && im.dunkel(b+1, y) {
				b++
			}
			x = b + 4
			n := float64(b - a + 1)
			if n < sMin*.7 || n > sMax {
				continue
			}
			// Oberkante und, unterhalb der runden Ecken, die Seiten suchen
			mx, oben := (a+b)/2, y
			for oben > 0 && im.dunkel(mx, oben-1) {
				oben--
			}
			if y-oben > 8 {
				continue
			}
			yy := oben + int(.2*n)
			l, r := a+2, b-2
			if !im.dunkel(l, yy) || !im.dunkel(r, yy) {
				continue
			}
			for l > 0 && im.dunkel(l-1, yy) {
				l--
			}
			for r < im.W-1 && im.dunkel(r+1, yy) {
				r++
			}
			s := r - l + 1
			if float64(s) < sMin || float64(s) > sMax || oben+s >= im.H {
				continue
			}
			neu := true
			for _, k := range ks {
				if abs(k.x-l) < s/3 && abs(k.y-oben) < s/3 {
					neu = false
				}
			}
			if !neu {
				continue
			}
			k := kachel{x: l, y: oben, s: s}
			if k.farbe = im.streifenFarbe(k); k.farbe != "" {
				ks = append(ks, k)
			}
		}
	}
	for _, k := range ks {
		reihe := []kachel{k}
		for len(reihe) < 5 {
			letzte, da := reihe[len(reihe)-1], false
			for _, n := range ks {
				if d := float64(n.x-letzte.x) / float64(k.s); abs(n.y-k.y) <= k.s/12 && abs(n.s-k.s) <= k.s/8 && d > 1.1 && d < 1.26 {
					reihe, da = append(reihe, n), true
					break
				}
			}
			if !da {
				break
			}
		}
		if len(reihe) == 4 && im.sendenKnopf(reihe) {
			for i := range reihe {
				reihe[i].kris = im.kristall(reihe[i])
				reihe[i].muster = im.muster(reihe[i])
			}
			out = append(out, auftrag{reihe})
		}
	}
	return
}

func (im *Img) streifenFarbe(k kachel) string {
	z := map[string]int{}
	n := 0
	for y := k.y + int(.93*float64(k.s)); y <= k.y+k.s; y++ {
		for x := k.x + k.s/4; x < k.x+k.s*3/4; x += 2 {
			r, g, b := im.px(x, y)
			h, s, v := hsv(uint8(r), uint8(g), uint8(b))
			if s < .45 || v < .85 {
				continue
			}
			n++
			switch {
			case h >= 18 && h <= 55:
				z["Orange"]++
			case h > 262 && h < 312:
				z["Lila"]++
			case h >= 190 && h <= 232:
				z["Blau"]++
			case h >= 80 && h <= 165:
				z["Grün"]++
			}
		}
	}
	for f, c := range z {
		if c*10 > n*7 && c > k.s/4 {
			return f
		}
	}
	return ""
}

// kristall: Nur er enthält Rot, Gelb, Grün und Blau zugleich.
func (im *Img) kristall(k kachel) bool {
	var h12 [12]int
	n := 0
	f := float64(k.s)
	for y := k.y + int(.04*f); y < k.y+int(.8*f); y++ {
		for x := k.x + int(.2*f); x < k.x+int(.8*f); x++ {
			r, g, b := im.px(x, y)
			h, s, v := hsv(uint8(r), uint8(g), uint8(b))
			n++
			if s > .45 && v > .45 {
				h12[min(11, int(h/30))]++
			}
		}
	}
	m := max(1, n*3/200) // 1,5 %
	return h12[0]+h12[11] > m && h12[1]+h12[2] > m && h12[3]+h12[4]+h12[5] > m && h12[6]+h12[7]+h12[8] > m
}

func (im *Img) sendenKnopf(r []kachel) bool {
	s := float64(r[0].s)
	cx := float64(r[0].x+r[3].x+r[3].s) / 2
	y := int(float64(r[0].y) + 1.7*s)
	if y >= im.H {
		return false
	}
	for _, d := range []float64{-.95, .95} {
		a, b, c := im.px(int(cx+d*s), y)
		if max(a, b, c) > 175 || max(a, b, c)-min(a, b, c) > 40 {
			return false
		}
	}
	a, b, c := im.px(int(cx), y+int(.62*s))
	return a+b+c > 520
}

// auftragRunde liest die Aufträge und zeigt bei einem Treffer die Warnung.
func (o *Overlay) auftragRunde(e Einstellungen, gen int64) bool {
	if !e.Auftraege {
		o.auftragSicht = false
		return false
	}
	im, ox, oy, err := aufnahme(2)
	if err != nil {
		o.auftragSicht = false
		return false
	}
	_, _, _, hoehe := schirm()
	as := leseAuftraege(im, hoehe)
	o.auftragSicht = len(as) > 0
	if len(as) == 0 {
		o.warnt = nil
		return false
	}
	var ws []warnung
	var ps []probe
	warnt := map[string]bool{}
	o.app.mu.Lock()
	bs := append([]Belohnung(nil), o.app.d.Belohnungen...)
	o.app.mu.Unlock()
	for _, a := range as {
		// Je Karte zählt der seltenste Treffer.
		var k *kachel
		id := ""
		for i := range a.ks {
			for _, b := range bs {
				if b.passt(a.ks[i]) && (k == nil || rangFarbe[a.ks[i].farbe] > rangFarbe[k.farbe]) {
					k, id = &a.ks[i], b.ID
				}
			}
		}
		if k == nil {
			continue
		}
		nr := fmt.Sprint((a.ks[0].x+k.s)/(2*k.s), id, k.farbe)
		warnt[nr] = true
		ws = append(ws, warnungFuer(a, k.farbe, ox, oy))
		p := probe{x: k.x + k.s/4 + ox, y: k.y + int(math.Round(.96*float64(k.s))) + oy}
		w := k.s / 2
		i := ((p.y-oy)*im.W + p.x - ox) * 3
		p.rgb = append([]uint8(nil), im.RGB[i:i+w*3]...)
		ps = append(ps, p)
		if e.AuftragTon && !o.warnt[nr] {
			ton()
		}
	}
	o.warnt = warnt
	if len(ws) == 0 {
		o.proben_(nil, gen, 0)
		o.verberge()
		o.setze("Tägliche Aufträge: Keine gesuchte Belohnung dabei.")
		return true
	}
	key := fmt.Sprint("auftrag", ws)
	if key != o.letztes || !o.sichtbar {
		img, x, y := o.maleWarnung(ws)
		uiZeige(img, x, y, func() bool { return o.gen.Load() == gen })
		o.letztes, o.sichtbar = key, true
	}
	o.proben_(ps, gen, 40*time.Millisecond)
	o.setze("Tägliche Aufträge: Gesuchte Belohnung gefunden!")
	return true
}

// proben_ setzt die Stellen für die Wache und wie lange nach dem Ausblenden Pause ist.
func (o *Overlay) proben_(ps []probe, gen int64, pause time.Duration) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.gen.Load() != gen {
		ps = nil
	}
	o.proben, o.pausenZeit = ps, pause
}

var rangFarbe = map[string]int{"Grün": 1, "Blau": 2, "Lila": 3, "Orange": 4}

type warnung struct {
	r     image.Rectangle // Karte
	s     int
	f     color.NRGBA
	knopf image.Point // Mitte des Aktualisieren-Knopfes, bleibt frei
}

func warnungFuer(a auftrag, farbe string, ox, oy int) warnung {
	s := float64(a.ks[0].s)
	x0, x1, y := float64(a.ks[0].x+ox), float64(a.ks[3].x+a.ks[3].s+ox), float64(a.ks[0].y+oy)
	w := warnung{r: image.Rect(int(x0-.25*s), int(y-5.27*s), int(x1+.24*s), int(y+2.36*s)), s: int(s), f: color.NRGBA{255, 48, 48, 255}}
	switch farbe {
	case "Lila":
		w.f = color.NRGBA{190, 70, 255, 255}
	case "Blau":
		w.f = color.NRGBA{50, 150, 255, 255}
	case "Grün":
		w.f = color.NRGBA{60, 210, 110, 255}
	}
	w.knopf = image.Pt(int(x1+.04*s), int(y-5.04*s))
	return w
}

func (o *Overlay) maleWarnung(ws []warnung) (*image.NRGBA, int, int) {
	var b image.Rectangle
	for _, w := range ws {
		b = b.Union(image.Rect(w.r.Min.X-w.s/4, w.r.Min.Y-w.s*13/10, w.r.Max.X+w.s*3/4, w.r.Max.Y+w.s/4))
	}
	img := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for _, w := range ws {
		r := w.r.Sub(b.Min)
		d := max(5, w.s/9) // Rahmen liegt außen, die Karte bleibt frei
		ecke := float64(w.s) * .28
		aus := r.Inset(-d)
		cx, cy := float64(aus.Min.X+aus.Max.X)/2, float64(aus.Min.Y+aus.Max.Y)/2
		hx, hy := float64(aus.Dx())/2, float64(aus.Dy())/2
		for y := aus.Min.Y - 1; y <= aus.Max.Y; y++ {
			for x := aus.Min.X - 1; x <= aus.Max.X; x++ {
				if x > aus.Min.X+d*4 && x < aus.Max.X-d*4 && y > aus.Min.Y+d*4 && y < aus.Max.Y-d*4 {
					x = aus.Max.X - d*4
				}
				er := ecke + float64(d)
				dx := math.Abs(float64(x)+.5-cx) - (hx - er)
				dy := math.Abs(float64(y)+.5-cy) - (hy - er)
				t := math.Hypot(math.Max(dx, 0), math.Max(dy, 0)) + math.Min(math.Max(dx, dy), 0) - er
				al := math.Min(1, math.Max(0, .5-t)) * math.Min(1, math.Max(0, t+float64(d)+.5))
				if kx, ky := x+b.Min.X-w.knopf.X, y+b.Min.Y-w.knopf.Y; kx*kx+ky*ky < w.s*w.s*37*37/10000 {
					continue
				}
				if al > 0 && image.Pt(x, y).In(img.Rect) {
					img.SetNRGBA(x, y, color.NRGBA{w.f.R, w.f.G, w.f.B, uint8(255 * al)})
				}
			}
		}
		h := w.s * 9 / 10
		breit := o.schildBreite("⚠ STOPP", h)
		o.schild(img, min(r.Max.X+w.s/2-breit, img.Rect.Dx()-breit-1), r.Min.Y-d-h-w.s/8, h, []stueck{{"⚠", farben["gelb"]}, {" STOPP", weiss}}, w.f, "")
	}
	return img, b.Min.X, b.Min.Y
}

func (o *Overlay) schildBreite(t string, h int) int {
	b := 0.0
	for _, r := range t {
		b += float64(o.zeichen[string(r)][1]) * float64(h) * .66 / 56
	}
	return int(b+2*float64(h)*.28) + 1
}

// tonDatei baut zwei kurze Töne als WAV im Speicher.
func tonDatei() []byte {
	const rate = 22050
	var d []byte
	for _, f := range []float64{880, 1320} {
		n := rate * 14 / 100
		for i := 0; i < n; i++ {
			huelle := math.Min(1, float64(min(i, n-i))/300)
			v := int16(9000 * huelle * math.Sin(2*math.Pi*f*float64(i)/rate))
			d = append(d, byte(v), byte(uint16(v)>>8))
		}
	}
	u32 := func(v int) []byte { return []byte{byte(v), byte(v >> 8), byte(v >> 16), byte(v >> 24)} }
	k := append([]byte("RIFF"), u32(36+len(d))...)
	k = append(k, "WAVEfmt "...)
	k = append(k, u32(16)...)
	k = append(k, 1, 0, 1, 0)
	k = append(k, u32(rate)...)
	k = append(k, u32(rate*2)...)
	k = append(k, 2, 0, 16, 0)
	k = append(k, "data"...)
	k = append(k, u32(len(d))...)
	return append(k, d...)
}
