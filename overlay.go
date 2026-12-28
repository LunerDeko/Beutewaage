package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed atlas.png
var atlasPNG []byte

//go:embed atlas.json
var atlasJSON []byte

// tasten: Name -> Modifikator und Tastencode für Windows.
var tasten = map[string][2]uint32{
	"Strg+F8": {2, 0x77}, "Strg+F9": {2, 0x78}, "Alt+F8": {1, 0x77}, "Alt+F9": {1, 0x78},
	"F8": {0, 0x77}, "F9": {0, 0x78}, "Keine": {0, 0},
}

// spur verfolgt ein Feld über mehrere Aufnahmen, damit Lesefehler nicht aufblitzen.
type spur struct {
	Feld
	treffer, fehlt int
}

type Overlay struct {
	mu       sync.Mutex
	app      *App
	an       bool
	status   string
	tastErr  string
	ignor    map[[2]int64]bool
	atlas    *image.Gray
	zeichen  map[string][2]int
	spuren   []spur
	letztes  string
	sichtbar bool
	hinweis  time.Time

	gen    atomic.Int64 // steigt mit jedem Esc; ältere Aufnahmen werden dann verworfen
	esc    time.Time    // gesetzt: Overlay ist nach Esc ausgeblendet
	voll   bool         // Rucksack voll
	lohnt  bool         // dabei gibt es einen lohnenden Tausch
	vollT  time.Time
	links  []Feld // eigene Items im Rucksack
	tresor []Feld // Items im Tresor, ohne Preis
	inv    bool   // eigenes Inventar ist zu sehen

	genAlt       int64     // zuletzt verarbeiteter Stand von gen
	pause        time.Time // nach dem Schließen kurz nichts Neues zeigen
	linksProben  []probe
	pausenZeit   time.Duration
	auftragSicht bool            // tägliche Aufträge sind offen
	warnt        map[string]bool // Karten, für die der Ton schon kam
	proben       []probe         // Stellen, an denen die Wache das Schließen erkennt
	linksT       time.Time
}

// probe ist ein Stück des Farbstreifens eines Feldes, so wie es beim Lesen aussah.
type probe struct {
	x, y int
	rgb  []uint8
}

func probenAus(im *Img, ox, oy int, fs []Feld) (ps []probe) {
	n := min(4, len(fs))
	for i := 0; i < n; i++ {
		f := fs[i*len(fs)/n]
		H := float64(f.H)
		p := probe{x: f.R - int(4*H), y: f.Y + f.H + int(math.Round(.5*H))}
		w := int(3 * H)
		lx, ly := p.x-ox, p.y-oy
		if lx < 0 || ly < 0 || lx+w > im.W || ly >= im.H {
			continue
		}
		a := (ly*im.W + lx) * 3
		p.rgb = append([]uint8(nil), im.RGB[a:a+w*3]...)
		ps = append(ps, p)
	}
	return
}

// wache prüft alle paar Millisekunden nur diese Stellen. Ändern sich die meisten, ist das
// Fenster im Spiel zu, und das Overlay verschwindet, ohne auf die nächste Aufnahme zu warten.
func (o *Overlay) wache() {
	uiThreadFest()
	for {
		time.Sleep(20 * time.Millisecond)
		o.pruefeProben()
	}
}

func (o *Overlay) pruefeProben() {
	o.mu.Lock()
	ps, g := o.proben, o.gen.Load()
	o.mu.Unlock()
	anders := 0
	for _, p := range ps {
		z := zeile(p.x, p.y, len(p.rgb)/3)
		if len(z) != len(p.rgb) {
			return
		}
		s := 0
		for i := range z {
			s += abs(int(z[i]) - int(p.rgb[i]))
		}
		if s > 20*len(z) {
			anders++
		}
	}
	if anders*2 <= len(ps) {
		return
	}
	o.mu.Lock()
	zu := o.gen.CompareAndSwap(g, g+1)
	if zu {
		o.proben = nil
		o.pause = time.Now().Add(o.pausenZeit)
	}
	o.mu.Unlock()
	if zu {
		uiZeige(nil, 0, 0, nil)
	}
}

func neuesOverlay(a *App) *Overlay {
	o := &Overlay{app: a, ignor: map[[2]int64]bool{}}
	p, err := png.Decode(bytes.NewReader(atlasPNG))
	if err == nil {
		o.atlas, _ = p.(*image.Gray)
	}
	_ = json.Unmarshal(atlasJSON, &o.zeichen)
	uiStart(func() {
		an, _ := o.stand()
		o.schalte(!an)
	}, o.escape)
	o.taste(a.d.Einstellungen.Taste)
	go o.laufe()
	go o.wache()
	return o
}

func (o *Overlay) stand() (bool, string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	s := o.status
	if !o.an {
		s = "Das Overlay ist aus."
	}
	if o.tastErr != "" {
		s += " " + o.tastErr
	}
	return o.an, s
}

func (o *Overlay) setze(s string) {
	o.mu.Lock()
	o.status = s
	o.mu.Unlock()
}

func (o *Overlay) schalte(an bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.an == an {
		return
	}
	o.an = an
	o.status = "Das Overlay sucht auf dem Bildschirm nach Items."
	o.hinweis = time.Now().Add(1500 * time.Millisecond)
	if !an {
		o.hinweis = time.Now().Add(1200 * time.Millisecond)
	}
}

func (o *Overlay) taste(t string) {
	c := tasten[t]
	uiTaste(c[0], c[1], func(ok bool) {
		o.mu.Lock()
		defer o.mu.Unlock()
		o.tastErr = ""
		if t != "Keine" {
			o.tastErr = "Taste: " + t + "."
			if !ok {
				o.tastErr = t + " ist schon von einem anderen Programm belegt. Wähl in den Einstellungen eine andere Taste."
			}
		}
	})
}

func (o *Overlay) ignoriere(i Item) {
	o.mu.Lock()
	o.ignor[[2]int64{i.Preis, i.Kg}] = true
	o.mu.Unlock()
}

// escape blendet sofort aus. Weiter geht es erst, wenn das Fenster im Spiel zu war.
func (o *Overlay) escape() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.an {
		return false
	}
	o.gen.Add(1)
	o.proben = nil
	o.esc = time.Now()
	return true
}

func (o *Overlay) laufe() {
	uiThreadFest()
	for {
		time.Sleep(o.runde())
	}
}

// runde macht eine Aufnahme, liest sie und verwirft sie. Rückgabe: Pause bis zur nächsten.
func (o *Overlay) runde() (pause time.Duration) {
	defer func() {
		if r := recover(); r != nil {
			o.setze(fmt.Sprint("Fehler beim Lesen des Bildschirms: ", r))
			pause = 2 * time.Second
		}
	}()
	o.mu.Lock()
	an, hinweis, esc := o.an, time.Now().Before(o.hinweis), o.esc
	gen, pausiert := o.gen.Load(), time.Now().Before(o.pause)
	o.mu.Unlock()
	if gen != o.genAlt { // seit der letzten Runde ausgeblendet
		o.genAlt, o.spuren, o.linksT = gen, nil, time.Time{}
		o.verberge()
	}
	if an && pausiert {
		return 30 * time.Millisecond
	}
	if !an {
		o.spuren = nil
		if hinweis {
			o.meldung("Overlay aus")
		} else {
			o.verberge()
		}
		return 100 * time.Millisecond
	}
	t0 := time.Now()
	o.app.mu.Lock()
	e := o.app.d.Einstellungen
	o.app.mu.Unlock()
	if o.auftragSicht && esc.IsZero() && o.auftragRunde(e, gen) {
		return max(80*time.Millisecond, time.Since(t0))
	}
	im, ox, oy, err := aufnahme(1)
	if err != nil {
		o.setze(err.Error())
		o.verberge()
		return time.Second
	}
	fs := leseFelder(im)
	if !esc.IsZero() {
		o.spuren = nil
		o.verberge()
		// Nach Esc: warten, bis alles zu ist. Bleibt sie offen, war Esc für etwas anderes.
		o.leseLinks()
		zu := len(fs) == 0 && !o.inv
		if zu && e.Auftraege {
			if b, _, _, err := aufnahme(2); err == nil {
				_, _, _, h := schirm()
				zu = len(leseAuftraege(b, h)) == 0
			}
		}
		if zu || t0.Sub(esc) > 1500*time.Millisecond {
			o.mu.Lock()
			if o.esc.Equal(esc) {
				o.esc = time.Time{}
			}
			o.mu.Unlock()
		}
		return 120 * time.Millisecond
	}
	for i := range fs {
		fs[i].X, fs[i].R, fs[i].Y = fs[i].X+ox, fs[i].R+ox, fs[i].Y+oy
	}
	alle := 900 * time.Millisecond
	if len(fs) == 0 {
		if o.spuren != nil {
			alle = 0 // Truhe gerade geschlossen: Inventar sofort nachprüfen
		}
		o.spuren = nil
	} else {
		alle = 600 * time.Millisecond
		if o.spuren == nil {
			alle = 0 // neue Truhe: eigenes Inventar sofort mitlesen
		}
		o.verfolge(fs)
	}
	if o.inv {
		alle = min(alle, 300*time.Millisecond)
	}
	if len(fs) == 0 && !o.inv && o.auftragRunde(e, gen) {
		o.spuren = nil
		return max(80*time.Millisecond, time.Since(t0))
	}
	proben := probenAus(im, ox, oy, fs)
	if t0.Sub(o.linksT) >= alle {
		o.linksProben = o.leseLinks()
	}
	if len(fs) == 0 {
		proben = o.linksProben
	}
	n := o.zeichne(gen)
	o.mu.Lock()
	if n == 0 || o.gen.Load() != gen {
		proben = nil
	}
	o.proben, o.pausenZeit = proben, 350*time.Millisecond
	o.mu.Unlock()
	switch {
	case n == 0 && hinweis:
		o.meldung("Overlay an")
	case n == 0:
		o.verberge()
	}
	switch {
	case len(fs) == 0 && n > 0:
		o.setze("Das Overlay zeigt einen Tipp für deinen Tresor.")
	case len(fs) == 0:
		o.setze("Das Overlay sucht auf dem Bildschirm nach Items.")
	case o.voll && !o.lohnt:
		o.setze("Rucksack voll: Hier lohnt sich kein Tausch.")
	case o.voll:
		o.setze("Rucksack voll: Das Overlay zeigt nur den besten Tausch.")
	default:
		o.setze(fmt.Sprintf("Das Overlay ist an und bewertet gerade %d Items.", len(fs)))
	}
	p := 450 * time.Millisecond
	if len(fs) > 0 {
		p = 150 * time.Millisecond
	}
	return max(p, 2*time.Since(t0)) // höchstens ein Drittel eines Kerns
}

// leseLinks liest das eigene Inventar: ob der Rucksack voll ist, seine Items und den Tresor.
func (o *Overlay) leseLinks() []probe {
	o.linksT = time.Now()
	im, ox, oy, err := aufnahme(0)
	if err != nil {
		return nil
	}
	hat, platz, rechts, unten, ok := rucksack(im)
	o.inv, o.links, o.tresor = ok, nil, nil
	if ok {
		o.voll, o.vollT = hat >= platz, time.Now()
	} else {
		if time.Since(o.vollT) > 3*time.Second {
			o.voll = false
		}
		return nil
	}
	for _, f := range leseAlle(im, true) {
		imTresor := f.Preis == 0 && f.R < rechts && f.Y > unten
		f.X, f.R, f.Y = f.X+ox, f.R+ox, f.Y+oy
		if imTresor {
			o.tresor = append(o.tresor, f)
		} else if f.Preis > 0 {
			o.links = append(o.links, f)
		}
	}
	return probenAus(im, ox, oy, o.links)
}

// tresorTipp sucht ein Rucksack-Item, das sicher wertvoller ist als ein Item im Tresor.
// Im Tresor steht kein Preis. Deshalb zählt dort der höchste Preis, den ein Item mit
// diesem Gewicht und dieser Seltenheit laut Tabelle haben kann.
func tresorTipp(e Einstellungen, items []Item, rucks, tresor []Feld) (rein, raus *Feld) {
	frei := e.TresorKg
	for _, t := range tresor {
		frei -= int64(t.Kg)
	}
	if !e.TresorTipps || frei < 0 {
		return nil, nil
	}
	sammeln := func(f Feld) bool {
		for _, i := range items {
			if i.Sammeln && i.Preis == int64(f.Preis) && i.Kg == int64(f.Kg) {
				return true
			}
		}
		return false
	}
	gewinn := 0
	for i := range rucks {
		b := &rucks[i]
		if sammeln(*b) || int64(b.Preis) < e.RefPreis {
			continue
		}
		if int64(len(tresor)) < e.TresorPlaetze && int64(b.Kg) <= frei && b.Preis > gewinn {
			gewinn, rein, raus = b.Preis, b, nil
		}
	}
	if rein != nil {
		return
	}
	for j := range tresor {
		t := &tresor[j]
		hoechst := int64(-1)
		for _, i := range items {
			if i.Kg == int64(t.Kg) && t.Seltenheit != "" && i.Seltenheit == t.Seltenheit {
				hoechst = max(hoechst, i.Preis)
			}
		}
		if hoechst < 0 {
			continue // unbekannt, lieber nichts raten
		}
		for i := range rucks {
			b := &rucks[i]
			if g := b.Preis - int(hoechst); g > gewinn && int64(b.Kg-t.Kg) <= frei && !sammeln(*b) {
				gewinn, rein, raus = g, b, t
			}
		}
	}
	return
}

func (o *Overlay) verfolge(fs []Feld) {
	alt := o.spuren
	da := make([]bool, len(alt))
	var neu []spur
	for _, f := range fs {
		s := spur{Feld: f, treffer: 1}
		for i, a := range alt {
			if !da[i] && math.Abs(float64(a.R-f.R)) < .6*float64(f.H) && math.Abs(float64(a.Y-f.Y)) < .6*float64(f.H) {
				da[i] = true
				if a.Preis == f.Preis && a.Kg == f.Kg {
					s.treffer = a.treffer + 1
					if f.Seltenheit == "" {
						s.Seltenheit = a.Seltenheit
					}
					if abs(a.X-f.X) <= 1 && abs(a.Y-f.Y) <= 1 {
						s.X, s.Y, s.R, s.H = a.X, a.Y, a.R, a.H // nicht zittern
					}
				}
				break
			}
		}
		neu = append(neu, s)
	}
	for i, a := range alt {
		if !da[i] && a.fehlt < 1 { // nur ein kurzer Aussetzer; ist alles weg, blendet runde() sofort aus
			a.fehlt++
			neu = append(neu, a)
		}
	}
	o.spuren = neu
}

func abs(a int) int { return max(a, -a) }

type marke struct {
	x, y, h int
	text    string
	unten   string // zweite Zeile
	z       string
	f, tf   color.NRGBA
	warnung bool
}

var weiss = color.NRGBA{240, 244, 243, 255}

func proKg(m marke, u Urteil) marke {
	m.unten = strconv.FormatInt(u.ProKg, 10) + "/kg"
	return m
}

func markeFuer(s Feld, u Urteil) marke {
	H := float64(s.H)
	m := marke{x: s.R - int(6.4*H), y: s.Y - int(5*H), h: int(1.55 * H), f: farben[u.Farbe], tf: weiss, warnung: u.Warnung}
	m.z = map[string]string{"gruen": "✓", "gelb": "=", "rot": "✗", "sammeln": "★"}[u.Farbe]
	if u.Farbe != "sammeln" {
		m.text = " " + strconv.FormatInt(min(u.Prozent, 99999), 10) + "%"
	}
	return m
}

type bewertet struct {
	f Feld
	u Urteil
}

// tausch vergleicht bei vollem Rucksack das günstigste eigene Item mit den gefundenen.
// Schilder gibt es nur, wenn rechts etwas mehr Geld bringt oder einen höheren Prozentwert hat.
// Mehr Geld geht vor, denn beim Tauschen bleibt die Zahl der Plätze gleich.
func tausch(links, rechts []bewertet) []marke {
	var l, geld, proz *bewertet
	for i := range links {
		if b := &links[i]; b.u.Farbe != "sammeln" && (l == nil || b.f.Preis < l.f.Preis) {
			l = b
		}
	}
	if l == nil {
		return nil
	}
	for i := range rechts {
		b := &rechts[i]
		if b.u.Farbe == "sammeln" {
			continue
		}
		if b.f.Preis > l.f.Preis && (geld == nil || b.f.Preis > geld.f.Preis) {
			geld = b
		}
		if b.u.Prozent > l.u.Prozent && (proz == nil || b.u.Prozent > proz.u.Prozent) {
			proz = b
		}
	}
	r, z, f := geld, "✓", farben["gruen"]
	if r == nil {
		r, z, f = proz, "=", farben["gelb"] // weniger Geld, aber im Verhältnis zu Platz und Gewicht besser
	}
	if r == nil {
		return nil
	}
	ml, mr := proKg(markeFuer(l.f, l.u), l.u), proKg(markeFuer(r.f, r.u), r.u)
	ml.z, ml.f, ml.warnung = "▼", farben["gelb"], false
	mr.z, mr.f, mr.warnung = z, f, false
	return []marke{ml, mr}
}

func tresorMarken(rein, raus *Feld) (ms []marke) {
	if rein == nil {
		return nil
	}
	f := farben["sammeln"]
	m := markeFuer(*rein, Urteil{Farbe: "sammeln"})
	m.z, m.text, m.f = "→", " Tresor", f
	ms = append(ms, m)
	if raus != nil {
		m := markeFuer(*raus, Urteil{Farbe: "sammeln"})
		m.x = raus.R - int(4.7*float64(raus.H)) // Tresorfelder sind schmaler
		m.y = raus.Y - int(3.3*float64(raus.H))
		m.z, m.text, m.f = "▼", " raus", f
		ms = append(ms, m)
	}
	return
}

func (o *Overlay) zeichne(gen int64) int {
	a := o.app
	var rechts, links []bewertet
	var vor []Item
	a.mu.Lock()
	e := a.d.Einstellungen
	werte := func(s Feld) (Urteil, Item, bool) {
		it := Item{Name: "Unbekannt", Preis: int64(s.Preis), Kg: int64(s.Kg), Seltenheit: s.Seltenheit}
		i := a.finde(it.Preis, it.Kg)
		if i >= 0 {
			it = a.d.Items[i]
		}
		return e.bewerte(it), it, i >= 0
	}
	for _, s := range o.spuren {
		u, it, da := werte(s.Feld)
		if !da && s.treffer < 2 {
			continue
		}
		if !da && s.treffer == 4 && s.Sicher > .8 && e.Merken {
			vor = append(vor, it)
		}
		rechts = append(rechts, bewertet{s.Feld, u})
	}
	for _, f := range o.links {
		u, _, _ := werte(f)
		links = append(links, bewertet{f, u})
	}
	rein, raus := tresorTipp(e, a.d.Items, o.links, o.tresor)
	a.mu.Unlock()
	for _, v := range vor {
		o.merke(v)
	}
	var ms []marke
	if o.voll && len(rechts) > 0 {
		ms = tausch(links, rechts)
		o.lohnt = len(ms) > 0
	} else {
		for _, b := range rechts {
			m := markeFuer(b.f, b.u)
			if e.ProKg && b.u.Farbe != "sammeln" {
				m = proKg(m, b.u)
			}
			ms = append(ms, m)
		}
	}
	ms = append(ms, tresorMarken(rein, raus)...)
	if len(ms) == 0 {
		return 0
	}
	key := fmt.Sprint(ms)
	if key == o.letztes && o.sichtbar {
		return len(ms)
	}
	img, x, y := o.male(ms)
	uiZeige(img, x, y, func() bool { return o.gen.Load() == gen })
	o.letztes, o.sichtbar = key, true
	return len(ms)
}

func (o *Overlay) merke(i Item) {
	o.mu.Lock()
	ig := o.ignor[[2]int64{i.Preis, i.Kg}]
	o.mu.Unlock()
	a := o.app
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, x := range a.d.Gesehen {
		ig = ig || x.Preis == i.Preis && x.Kg == i.Kg
	}
	if ig || len(a.d.Gesehen) >= 300 {
		return
	}
	neu := a.d
	neu.Gesehen = append(append([]Item(nil), a.d.Gesehen...), i)
	if a.sichern(neu) == nil {
		a.d = neu
	}
}

func (o *Overlay) verberge() {
	if o.sichtbar {
		uiZeige(nil, 0, 0, nil)
		o.sichtbar, o.letztes = false, ""
	}
}

func (o *Overlay) meldung(s string) {
	if o.letztes == s && o.sichtbar {
		return
	}
	x, y, w, _ := schirm()
	h := max(34, w/55)
	img := image.NewNRGBA(image.Rect(0, 0, h*8, h+4))
	b := o.schild(img, 0, 2, h, []stueck{{s, color.NRGBA{234, 241, 239, 255}}}, color.NRGBA{233, 196, 106, 255}, "")
	uiZeige(img, x-b/2, y+h, nil)
	o.letztes, o.sichtbar = s, true
}

type stueck struct {
	t string
	f color.NRGBA
}

var farben = map[string]color.NRGBA{"gruen": {88, 220, 140, 255}, "gelb": {250, 212, 80, 255}, "rot": {255, 120, 105, 255}, "sammeln": {143, 211, 255, 255}}

func (o *Overlay) male(ms []marke) (*image.NRGBA, int, int) {
	x0, y0, x1, y1 := ms[0].x, ms[0].y, 0, 0
	for _, m := range ms {
		x0, y0 = min(x0, m.x), min(y0, m.y)
		x1, y1 = max(x1, m.x+m.h*5), max(y1, m.y+2*m.h)
	}
	x0, y0 = x0-2, y0-2
	img := image.NewNRGBA(image.Rect(0, 0, x1-x0+4, y1-y0+4))
	for _, m := range ms {
		t := []stueck{{m.z, m.f}}
		if m.text != "" {
			t = append(t, stueck{m.text, m.tf})
		}
		if m.warnung {
			t = append(t, stueck{" ⚠", farben["gelb"]})
		}
		o.schild(img, m.x-x0, m.y-y0, m.h, t, m.f, m.unten)
	}
	return img, x0, y0
}

// schild zeichnet ein dunkles Schild mit farbigem Rand und liefert seine Breite.
func (o *Overlay) schild(img *image.NRGBA, x, y, h int, ts []stueck, rand color.NRGBA, unten string) int {
	k := float64(h) * .66 / 56 // Schriftgröße im Verhältnis zum Atlas
	breite := func(t string) (b float64) {
		for _, r := range t {
			b += float64(o.zeichen[string(r)][1]) * k
		}
		return
	}
	pad := float64(h) * .28
	w := 2 * pad
	for _, t := range ts {
		w += breite(t.t)
	}
	const klein = .8 // Schriftgröße der zweiten Zeile
	hoehe := h
	if unten != "" {
		w = max(w, 2*pad+breite(unten)*klein)
		hoehe = int(float64(h) * 1.62)
	}
	r := float64(h) * .28
	for py := 0; py < hoehe; py++ {
		for px := 0; px < int(w)+1; px++ {
			dx := math.Abs(float64(px)+.5-w/2) - (w/2 - r)
			dy := math.Abs(float64(py)+.5-float64(hoehe)/2) - (float64(hoehe)/2 - r)
			d := math.Hypot(math.Max(dx, 0), math.Max(dy, 0)) + math.Min(math.Max(dx, dy), 0) - r
			if a := math.Min(1, math.Max(0, .5-d)); a > 0 {
				g := color.NRGBA{16, 24, 27, uint8(235 * a)}
				if d > -math.Max(1.6, float64(h)*.07) {
					g = color.NRGBA{rand.R, rand.G, rand.B, uint8(255 * a)}
				}
				if image.Pt(x+px, y+py).In(img.Rect) {
					img.SetNRGBA(x+px, y+py, g)
				}
			}
		}
	}
	schreibe := func(ts []stueck, mitte, k float64) {
		cx := float64(x) + pad
		oben := mitte - 40*k // Mitte der Ziffern liegt im Atlas bei y=40
		for _, t := range ts {
			for _, c := range t.t {
				z := o.zeichen[string(c)]
				for py := int(oben); py < int(oben+80*k)+1; py++ {
					for px := int(cx); px <= int(cx+float64(z[1])*k); px++ {
						a := o.deckung(float64(z[0])+(float64(px)-cx)/k, (float64(py)-oben)/k, 1/k, z)
						if a > 0 && image.Pt(px, py).In(img.Rect) {
							u := img.NRGBAAt(px, py)
							m := func(v, n uint8) uint8 { return uint8(float64(v)*(1-a) + float64(n)*a) }
							img.SetNRGBA(px, py, color.NRGBA{m(u.R, t.f.R), m(u.G, t.f.G), m(u.B, t.f.B), max(u.A, uint8(255*a))})
						}
					}
				}
				cx += float64(z[1]) * k
			}
		}
	}
	schreibe(ts, float64(y)+float64(h)*.5, k)
	if unten != "" {
		schreibe([]stueck{{unten, weiss}}, float64(y)+float64(h)*1.12, k*klein)
	}
	return int(w) + 1
}

func (o *Overlay) deckung(x, y, s float64, z [2]int) float64 {
	n, t := 0, 0
	for j := int(y); j < int(math.Ceil(y+s)); j++ {
		for i := int(x); i < int(math.Ceil(x+s)); i++ {
			n++
			if i >= z[0] && i < z[0]+z[1] && j >= 0 && j < o.atlas.Rect.Dy() && i < o.atlas.Rect.Dx() {
				t += int(o.atlas.GrayAt(i, j).Y)
			}
		}
	}
	if n == 0 {
		return 0
	}
	return float64(t) / float64(n) / 255
}
