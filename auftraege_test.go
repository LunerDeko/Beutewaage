package main

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"testing"
	"time"
)

// orange färbt ein lila Feld so um, wie orange Felder im Spiel aussehen (Kristall bleibt).
func orange(src image.Image, k kachel) *image.RGBA {
	o := image.NewRGBA(src.Bounds())
	draw.Draw(o, o.Rect, src, src.Bounds().Min, draw.Src)
	for y := k.y; y < k.y+k.s; y++ {
		for x := k.x; x < k.x+k.s; x++ {
			c := o.RGBAAt(x, y)
			h, s, v := hsv(c.R, c.G, c.B)
			if h > 235 && h < 312 && s > .2 && s < .62 && (y > k.y+k.s*4/5 || x < k.x+k.s/5 || x > k.x+k.s*4/5) {
				t := math.Min(1, (v-.31)/.69)
				o.SetRGBA(x, y, color.RGBA{uint8(61 + 194*t), uint8(61 + 124*t), uint8(80 - 20*t), 255})
			}
		}
	}
	return o
}

func TestAuftraege(t *testing.T) {
	brauchtBilder(t)
	loadTemplates()
	src := loadPic("2b3fb1d2")
	for _, f := range []float64{.6, .75, 1, 1.5} {
		im := toImg(scale(src, f))
		t0 := time.Now()
		as := leseAuftraege(im, im.H)
		s := ""
		for _, a := range as {
			for _, k := range a.ks {
				s += k.farbe[:1]
				if k.kris {
					s += "*"
				}
			}
			s += " "
		}
		fmt.Println(f, s, time.Since(t0))
		if s != "BBL*L BBL*L BBBL BBBL BBBL " {
			t.Errorf("%v: %s", f, s)
		}
	}
	// Andere Ansichten dürfen nichts auslösen
	for _, id := range []string{"7852d117", "d24ebd15", "d25066ef", "2d347dea", "cdb247ee"} {
		if im := toImg(loadPic(id)); len(leseAuftraege(im, im.H)) > 0 {
			t.Error("falscher Treffer", id)
		}
	}
	im := toImg(src)
	k := leseAuftraege(im, im.H)[1].ks[2]
	or := orange(src, k)
	p := t.TempDir() + "/b.png"
	lade := func(i image.Image) {
		g, _ := os.Create(p)
		_ = png.Encode(g, i)
		g.Close()
	}
	t.Setenv("BEUTEWAAGE_TESTBILD", p)
	a := &App{d: standard(), dir: t.TempDir()}
	o := &Overlay{app: a, an: true, ignor: map[[2]int64]bool{}}
	q, _ := png.Decode(mustOpen("atlas.png"))
	o.atlas = q.(*image.Gray)
	j, _ := os.ReadFile("atlas.json")
	_ = json.Unmarshal(j, &o.zeichen)
	toene := 0
	ton = func() { toene++ }
	defer func() { ton = spieleTon }()
	pruefe := func(was string, i image.Image, sicht bool, ton int) {
		lade(i)
		toene = 0
		o.runde()
		o.runde()
		if o.sichtbar != sicht || toene != ton {
			_, s := o.stand()
			t.Errorf("%s: sichtbar %v Töne %d (%s)", was, o.sichtbar, toene, s)
		}
	}
	pruefe("nur lila, Option aus", src, false, 0)
	pruefe("orange ohne Ton", or, true, 0)
	b, _ := os.ReadFile(p + ".overlay.png")
	_ = os.WriteFile("/tmp/auftrag.png", b, 0o644)
	// Überlagertes Bild wird genauso gelesen
	d, _ := png.Decode(mustOpen(p + ".overlay.png"))
	pruefe("mit eigenem Rahmen im Bild", d, true, 0)
	// Wegaktualisiert: Wache blendet aus
	lade(src)
	o.pruefeProben()
	if o.gen.Load() != 1 {
		t.Error("Wache schweigt")
	}
	time.Sleep(60 * time.Millisecond)
	a.d.Einstellungen.AuftragTon = true
	pruefe("wieder nur lila", src, false, 0)
	pruefe("orange mit Ton", or, true, 1)
	pruefe("Ton nur einmal", or, true, 0)
	a.d.Belohnungen[0].Farben = []string{"Lila", "Orange"}
	pruefe("lila dazu", or, true, 1)
	b, _ = os.ReadFile(p + ".overlay.png")
	_ = os.WriteFile("/tmp/auftrag2.png", b, 0o644)
	// eigene Belohnung: Stern in Blau, danach ausgeschaltet
	a.d.Belohnungen[0].An = false
	a.d.Belohnungen = append(a.d.Belohnungen, Belohnung{ID: "x", Name: "Stern", Farben: []string{"Blau"}, An: true, Muster: leseAuftraege(im, im.H)[2].ks[2].muster})
	pruefe("Stern", src, true, 1)
	b, _ = os.ReadFile(p + ".overlay.png")
	_ = os.WriteFile("/tmp/auftrag3.png", b, 0o644)
	pruefe("Stern auf neuem Bild", loadPic("3ce35d6e"), true, 1)
	a.d.Belohnungen[1].Farben = []string{"Orange"}
	pruefe("Stern nur in Orange", src, false, 0)
	a.d.Belohnungen[0].An = true
	pruefe("Aufträge zu", image.NewRGBA(src.Bounds()), false, 0)
	a.d.Einstellungen.Auftraege = false
	pruefe("abgeschaltet", or, false, 0)
	pruefe("Eggheist geht weiter", loadPic("7852d117"), true, 0)
}

func TestHeimatUebernahme(t *testing.T) {
	p := t.TempDir() + "/d.json"
	_ = os.WriteFile(p, []byte(`{"format":2,"items":[],"einstellungen":{"auftraege":true,"auftragLila":true,"auftragTon":true}}`), 0o644)
	d, err := liesDaten(p)
	if err != nil || len(d.Belohnungen) != 1 || len(d.Belohnungen[0].Farben) != 2 || d.Einstellungen.AuftragLila || !d.Einstellungen.AuftragTon {
		t.Errorf("%v %+v", err, d)
	}
}
