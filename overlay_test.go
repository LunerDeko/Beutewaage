package main

import (
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"testing"
	"time"
)

type soll struct {
	id string
	w  string
}

func TestFelderWerte(t *testing.T) {
	brauchtBilder(t)
	loadTemplates()
	for _, s := range []soll{
		{"d6dadf0e", "70000/1/Orange 18000/1/Orange 3516/1/Lila 22500/1/Orange 4505/2/Lila 4505/2/Lila 13509/3/Orange "},
		{"a18f0587", "6287/3/Lila 3890/2/Lila 5283/3/Lila 3293/1/Lila 14400/3/Orange 4505/2/Lila 42484/6/Orange "},
		{"d25066ef", "3516/1/Lila 2989/1/Lila 13200/2/Orange 3413/1/Lila 2989/1/Lila 6033/4/Lila 6287/3/Lila 4505/2/Lila 4505/2/Lila 3890/2/Lila 3293/1/Lila 4505/2/Lila 5283/3/Lila 3516/1/Lila "},
		{"d7cbcd2b", "775/1/Grün 819/1/Grün 8735/4/Lila "},
		{"e1af9f8a", "881/1/Grün 3516/1/Lila 17280/3/Orange 1907/2/Blau "},
		{"2d347dea", "1608/1/Blau 6750/1/Lila 2070/2/Blau 3039/1/Lila 8735/4/Lila 3890/2/Lila 5672/3/Lila 3112/3/Blau 6033/4/Lila "},
		{"09d0411c", "2673/2/Blau 462/2/Grau 7000/1/Blau 381/1/Grau "},
		{"ef9de5d5", ""},
	} {
		for _, f := range []float64{1, 1.33, 1.5} {
			im := loadPic(s.id)
			if f != 1 {
				im = scale(im, f)
			}
			g := ""
			for _, x := range leseFelder(toImg(im)) {
				g += fmt.Sprintf("%d/%d/%s ", x.Preis, x.Kg, x.Seltenheit)
			}
			if g != s.w {
				t.Errorf("%v %s:\n ist  %s\n soll %s", f, s.id, g, s.w)
			}
		}
	}
}

func TestOverlayBild(t *testing.T) {
	brauchtBilder(t)
	loadTemplates()
	a := &App{d: standard(), dir: t.TempDir()}
	o := &Overlay{app: a, ignor: map[[2]int64]bool{}}
	p, _ := png.Decode(mustOpen("atlas.png"))
	o.atlas = p.(*image.Gray)
	b, _ := os.ReadFile("atlas.json")
	_ = json.Unmarshal(b, &o.zeichen)
	// großes Bild 2560x1440 mit zwei Fenstern
	g := image.NewRGBA(image.Rect(0, 0, 2560, 1440))
	for i := range g.Pix {
		g.Pix[i] = uint8(90 + (i/10240)%120)
	}
	for i, id := range []string{"d25066ef", "2d347dea", "09d0411c"} {
		q := loadPic(id)
		draw.Draw(g, q.Bounds().Add(image.Pt(60+i*830, 250)), q, q.Bounds().Min, draw.Src)
	}
	a.d.Items = a.d.Items[:len(a.d.Items)-1] // Perlenarmband unbekannt
	t0 := time.Now()
	im := toImg(g)
	t1 := time.Now()
	fs := leseFelder(im)
	fmt.Println("Kopie", t1.Sub(t0), "Lesen", time.Since(t1), len(fs))
	for i := 0; i < 5; i++ {
		o.verfolge(fs)
		o.zeichne(0)
	}
	if len(a.d.Gesehen) != 1 || a.d.Gesehen[0].Preis != 381 {
		t.Errorf("vorgemerkt: %+v", a.d.Gesehen)
	}
	var ms []marke
	for _, s := range o.spuren {
		ms = append(ms, markeFuer(s.Feld, a.d.Einstellungen.bewerte(Item{Preis: int64(s.Preis), Kg: int64(s.Kg)})))
	}
	img, x, y := o.male(ms)
	draw.Draw(g, img.Rect.Add(image.Pt(x, y)), img, image.Point{}, draw.Over)
	f, _ := os.Create("/tmp/ov.png")
	png.Encode(f, g)
	f.Close()
	// Das Overlay steht mit im nächsten Bild und darf das Lesen nicht stören
	n := leseFelder(toImg(g))
	if len(n) != len(fs) {
		t.Errorf("mit Overlay %d statt %d Felder", len(n), len(fs))
	}
	for i := range min(len(n), len(fs)) {
		if n[i].Preis != fs[i].Preis || n[i].Kg != fs[i].Kg {
			t.Errorf("%+v / %+v", n[i], fs[i])
		}
	}
}

func TestErgaenzen(t *testing.T) {
	d := standard()
	var alt []Item
	for _, i := range d.Items {
		if !unbekannt(i.Name) {
			alt = append(alt, i)
		}
	}
	d.Items = append(alt[1:], Item{Name: "Mein Granatapfel", Preis: 13509, Kg: 3})
	d.ergaenzen()
	if len(d.Items) != 46-1+1+21 {
		t.Error(len(d.Items))
	}
}

func mustOpen(p string) *os.File {
	f, err := os.Open(p)
	if err != nil {
		panic(err)
	}
	return f
}

// Echtes Vollbild mit 17/18 Plätzen, daraus auch eines mit 18/18.
func TestVollbild(t *testing.T) {
	brauchtBilder(t)
	loadTemplates()
	src := loadPic("7852d117")
	b := src.Bounds()
	voll := image.NewRGBA(b)
	draw.Draw(voll, b, src, b.Min, draw.Src)
	acht := image.Rect(376, 500, 391, 530)
	draw.Draw(voll, image.Rect(346, 500, 361, 530), src, acht.Min, draw.Src)
	for _, f := range []float64{1, 1.3} {
		for _, v := range []struct {
			im image.Image
			n  int
		}{{src, 17}, {voll, 18}} {
			h, p, _, _, ok := rucksack(toImg(scale(v.im, f).(*image.RGBA).SubImage(image.Rect(0, 0, int(float64(b.Dx())*f)/2, int(float64(b.Dy())*f)))))
			if !ok || h != v.n || p != 18 {
				t.Errorf("%v: %d/%d %v", f, h, p, ok)
			}
		}
	}
	for i, im := range []image.Image{src, voll} {
		p := t.TempDir() + "/b.png"
		g, _ := os.Create(p)
		png.Encode(g, im)
		g.Close()
		t.Setenv("BEUTEWAAGE_TESTBILD", p)
		a := &App{d: standard(), dir: t.TempDir()}
		o := &Overlay{app: a, an: true, ignor: map[[2]int64]bool{}}
		q, _ := png.Decode(mustOpen("atlas.png"))
		o.atlas = q.(*image.Gray)
		j, _ := os.ReadFile("atlas.json")
		_ = json.Unmarshal(j, &o.zeichen)
		for k := 0; k < 3; k++ {
			o.runde()
		}
		r, _ := os.ReadFile(p + ".overlay.png")
		os.WriteFile(fmt.Sprintf("/tmp/voll%d.png", i), r, 0o644)
		_, s := o.stand()
		fmt.Println(i, o.voll, len(o.links), s)
		if o.voll != (i == 1) || !o.sichtbar {
			t.Error("falscher Zustand")
		}
		// Wache: unverändertes Bild lässt alles stehen, geschlossene Truhe blendet ohne Esc aus
		o.pruefeProben()
		if len(o.proben) == 0 || o.gen.Load() != 0 {
			t.Error("Wache schlägt grundlos an")
		}
		zu, _ := os.Create(p)
		png.Encode(zu, image.NewRGBA(b))
		zu.Close()
		o.pruefeProben()
		o.runde()
		if o.gen.Load() != 1 || o.sichtbar {
			t.Error("Wache hat das Schließen übersehen")
		}
		g, _ = os.Create(p)
		png.Encode(g, im)
		g.Close()
		time.Sleep(400 * time.Millisecond)
		o.runde()
		o.runde()
		if !o.sichtbar {
			t.Error("nach der Wache nicht wieder da")
		}
		// Esc blendet aus, auch eine schon laufende Aufnahme darf nichts mehr zeigen
		o.escape()
		o.runde()
		if o.sichtbar {
			t.Error("nach Esc noch sichtbar")
		}
		o.runde()
		if o.sichtbar || o.esc.IsZero() {
			t.Error("zu früh wieder da")
		}
		// Truhe zu: Sperre weg, kein Schild; Truhe wieder auf: Schilder da
		leer, _ := os.Create(p)
		png.Encode(leer, image.NewRGBA(image.Rect(0, 0, 800, 400)))
		leer.Close()
		o.runde()
		if !o.esc.IsZero() || o.sichtbar {
			t.Error("Sperre bleibt")
		}
		g, _ = os.Create(p)
		png.Encode(g, im)
		g.Close()
		o.runde()
		o.runde()
		if !o.sichtbar {
			t.Error("kommt nicht wieder")
		}
	}
}

// Echter voller Rucksack mit roter Zahl.
func TestVollRot(t *testing.T) {
	brauchtBilder(t)
	loadTemplates()
	for _, f := range []float64{.75, 1, 1.25, 1.5} {
		im := toImg(scale(loadPic("d24ebd15"), f))
		h, p, _, _, ok := rucksack(im)
		if !ok || h != 18 || p != 18 {
			t.Errorf("%v: %d/%d %v", f, h, p, ok)
		}
	}
	e := standard().Einstellungen
	var l []bewertet
	for _, x := range leseFelder(toImg(loadPic("d24ebd15"))) {
		l = append(l, bewertet{x, e.bewerte(Item{Preis: int64(x.Preis), Kg: int64(x.Kg)})})
	}
	m := tausch(l, []bewertet{{f: Feld{Preis: 13919}, u: Urteil{Prozent: 142, Farbe: "gruen"}}})
	if len(l) != 18 || m != nil { // 13919 und 142 % sind beide schlechter als 16762 und 172 %
		t.Errorf("%d %+v", len(l), m)
	}
}

func TestTausch(t *testing.T) {
	b := func(preis int, p int64, f string) bewertet {
		return bewertet{Feld{Preis: preis}, Urteil{Prozent: p, Farbe: f}}
	}
	// Es zählt der Geldwert, nicht die Prozentzahl
	m := tausch([]bewertet{b(500, 7, "sammeln"), b(19228, 151, "gruen"), b(16762, 172, "gruen")}, []bewertet{b(1573, 23, "rot"), b(17280, 160, "gruen")})
	if len(m) != 2 || m[0].text != " 172%" || m[1].text != " 160%" || m[1].z != "✓" {
		t.Errorf("%+v", m)
	}
	// weniger Geld, aber mehr Prozent: zeigen, gelb
	m = tausch([]bewertet{b(13509, 138, "gruen")}, []bewertet{b(13493, 163, "gruen"), b(1573, 23, "rot")})
	if len(m) != 2 || m[1].z != "=" || m[1].text != " 163%" {
		t.Errorf("%+v", m)
	}
	// mehr Geld, aber weniger Prozent: zeigen
	if m = tausch([]bewertet{b(18000, 266, "gruen")}, []bewertet{b(19228, 151, "gruen")}); len(m) != 2 || m[1].z != "✓" {
		t.Errorf("%+v", m)
	}
	// beides gleich oder schlechter: nichts zeigen
	if m = tausch([]bewertet{b(13509, 138, "gruen")}, []bewertet{b(13509, 138, "gruen"), b(2989, 44, "rot")}); m != nil {
		t.Errorf("%+v", m)
	}
}

func half(p image.Image) image.Image {
	b := p.Bounds()
	h := image.NewRGBA(image.Rect(0, 0, b.Dx()/2, b.Dy()))
	draw.Draw(h, h.Rect, p, b.Min, draw.Src)
	return h
}

func TestTresor(t *testing.T) {
	brauchtBilder(t)
	loadTemplates()
	e, items := standard().Einstellungen, standard().Items
	im := toImg(loadPic("d24ebd15"))
	_, _, r, u, _ := rucksack(im)
	var b, s []Feld
	for _, f := range leseAlle(im, true) {
		if f.Preis > 0 {
			b = append(b, f)
		} else if f.R < r && f.Y > u {
			s = append(s, f)
		}
	}
	rein, raus := tresorTipp(e, items, b, s)
	if len(b) != 18 || len(s) != 3 || rein == nil || raus == nil || rein.Preis != 70000 || raus.Kg != 3 {
		t.Fatalf("%d %d %+v %+v", len(b), len(s), rein, raus)
	}
	// freier Platz: einfach das wertvollste, das noch passt
	if rein, raus = tresorTipp(e, items, b, s[:2]); rein == nil || raus != nil || rein.Preis != 70000 {
		t.Errorf("%+v %+v", rein, raus)
	}
	// schon gut gefüllt: kein Tipp
	if rein, _ = tresorTipp(e, items, []Feld{{Preis: 28080, Kg: 3}}, s); rein != nil {
		t.Errorf("%+v", rein)
	}
	// zu schwer
	if rein, raus = tresorTipp(e, items, []Feld{{Preis: 900000, Kg: 9}}, s); rein != nil && int64(rein.Kg-raus.Kg) > 2 {
		t.Errorf("%+v", rein)
	}
	if h, p, _, _, ok := rucksack(toImg(loadPic("61c2b35f"))); !ok || h != 0 || p != 18 {
		t.Errorf("leer: %d/%d %v", h, p, ok)
	}
}
