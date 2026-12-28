package main

import (
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"strconv"
	"strings"
	"testing"
)

type lab struct {
	id, name string
	p, kg, w int
	s        string
}

func labels() (o []lab) {
	b, _ := os.ReadFile("train/labels.txt")
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		f := strings.Split(l, "|")
		p, _ := strconv.Atoi(f[2])
		k, _ := strconv.Atoi(f[3])
		w, _ := strconv.Atoi(f[4])
		o = append(o, lab{f[0], f[1], p, k, w, f[5]})
	}
	return
}
func loadPic(id string) image.Image {
	f, err := os.Open("/mnt/user-data/uploads/" + id + "-image.png")
	if err != nil {
		panic(err)
	}
	defer f.Close()
	i, _, err := image.Decode(f)
	if err != nil {
		panic(err)
	}
	return i
}

// Bootstrap: k/g/Ziffern über die bekannte Lage der ersten Karte
func TestTrain(t *testing.T) {
	if os.Getenv("TRAIN") == "" {
		t.Skip()
	}
	templates = nil
	add := func(im *Img, g Glyph, c, set, src string, rel, low float64) {
		f := im.feature(g)
		for _, o := range templates {
			if o.C == c && o.Set == set && o.Src != src && corr(o.V, f) > .985 && os.Getenv("ALL") == "" {
				return
			}
		}
		templates = append(templates, Template{c, set, float64(g.W) / float64(g.H), rel, low, f, src})
	}
	im := toImg(loadPic("cdb247ee"))
	for _, g := range glyphs(im) {
		if g.X == 249 && g.Y == 225 {
			add(im, g, "k", "k", "cdb247ee", 0, 0)
		}
		if g.X == 264 && g.Y == 232 {
			add(im, g, "g", "k", "cdb247ee", 0, 0)
		}
	}
	boot := len(templates)
	for _, l := range labels() {
		im := toImg(loadPic(l.id))
		as := findAnchors(im)
		if len(as) != 1 {
			t.Errorf("%s %s: %d Anker", l.id, l.name, len(as))
			continue
		}
		a := as[0]
		if boot > 0 {
			add(im, a.k, "k", "k", l.id, 0, 0)
			add(im, a.g, "g", "k", l.id, 0, 0)
		}
		ks, ps := strconv.Itoa(l.kg), strconv.Itoa(l.p)
		if len(ks) != len(a.kgDigits) || len(ps) != len(a.price) {
			t.Errorf("%s: kg %d preis %d/%d", l.name, len(a.kgDigits), len(a.price), len(ps))
			continue
		}
		for i, g := range a.kgDigits {
			add(im, g, ks[i:i+1], "k", l.id, 0, 0)
		}
		for i, g := range a.price {
			add(im, g, ps[i:i+1], "p", l.id, 0, 0)
			if ps[i] == '0' {
				add(im, g, "0", "k", l.id, 0, 0)
			}
		}
		var js []joined
		var caps, bases []float64
		for _, ln := range a.name {
			for _, j := range join(ln) {
				js = append(js, j)
				caps = append(caps, float64(ln[0].H))
				bases = append(bases, float64(ln[0].B()))
			}
		}
		var want []string
		for _, r := range strings.ReplaceAll(l.name, " ", "") {
			want = append(want, string(r))
		}
		if len(want) == len(js)+1 { // "rt" berührt sich
			for i := range want {
				if i+1 < len(want) && want[i] == "r" && want[i+1] == "t" {
					want = append(append(append([]string{}, want[:i]...), "rt"), want[i+2:]...)
					break
				}
			}
		}
		if len(want) != len(js) {
			t.Errorf("%s: %d Zeichen statt %d (%d Zeilen)", l.name, len(js), len(want), len(a.name))
			continue
		}
		for i, j := range js {
			if j.OnlyPt {
				continue
			}
			c := want[i]
			if b, ok := map[string]string{"ä": "a", "ö": "o", "ü": "u"}[c]; ok {
				c = b
			}
			add(im, j.G, c, "n", l.id, float64(j.G.H)/caps[i], (float64(j.G.B())-bases[i])/caps[i])
		}
	}
	if f, err := os.Open("train/extra.png"); err == nil {
		p, _, _ := image.Decode(f)
		im := toImg(p)
		var h Glyph
		for _, g := range glyphs(im) {
			if g.X < 60 {
				h = g
			}
		}
		for _, g := range glyphs(im) {
			i := (g.X - 5) / 60
			if i > 0 {
				c := string([]rune("HqvxyIJQUXYß")[i])
				add(im, g, c, "n", "font", float64(g.H)/float64(h.H), float64(g.B()-h.B())/float64(h.H))
			}
		}
	}
	if os.Getenv("LOO") == "" {
		for i := range templates {
			templates[i].Src = ""
		}
	}
	b, _ := json.Marshal(templates)
	os.WriteFile("templates.json", b, 0o644)
	fmt.Println(len(templates), "Vorlagen", len(b)/1024, "KB")
}

func check(t *testing.T, tag string, mod func(image.Image) image.Image) {
	ok := 0
	for _, l := range labels() {
		if os.Getenv("LOO") != "" {
			skipSrc = l.id
		}
		k, err := erkenne(mod(loadPic(l.id)))
		if err == nil && k.Name == l.name && k.Preis == l.p && k.Kg == l.kg && k.Wertung == l.w && k.Seltenheit == l.s {
			ok++
		} else {
			fmt.Printf("%s: soll %+v ist %+v %v\n", tag, l, k, err)
		}
	}
	skipSrc = ""
	fmt.Println(tag, ok, "von", len(labels()))
}

func TestErkennung(t *testing.T) {
	brauchtBilder(t)
	loadTemplates()
	check(t, "Original", func(i image.Image) image.Image { return i })
	if os.Getenv("LOO") != "" {
		return
	}
	for _, f := range []float64{.6, .75, 1.25, 1.5, 2} {
		check(t, fmt.Sprint("Skaliert ", f), func(i image.Image) image.Image { return scale(i, f) })
	}
	check(t, "Vollbild", func(i image.Image) image.Image {
		o := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
		for k := range o.Pix {
			o.Pix[k] = uint8(120 + (k/7680)%100)
		}
		draw.Draw(o, i.Bounds().Add(image.Pt(1100, 300)), i, i.Bounds().Min, draw.Src)
		draw.Draw(o, image.Rect(50, 50, 600, 900), image.White, image.Point{}, draw.Src)
		return o
	})
}

func scale(i image.Image, f float64) image.Image {
	b := i.Bounds()
	w, h := int(float64(b.Dx())*f), int(float64(b.Dy())*f)
	o := image.NewRGBA(image.Rect(0, 0, w, h))
	const n = 4
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var s [3]float64
			for j := 0; j < n; j++ {
				for k := 0; k < n; k++ {
					fx := (float64(x)+(float64(k)+.5)/n)/f - .5
					fy := (float64(y)+(float64(j)+.5)/n)/f - .5
					x0, y0 := int(fx), int(fy)
					u, v := fx-float64(x0), fy-float64(y0)
					for _, q := range [][3]float64{{0, 0, (1 - u) * (1 - v)}, {1, 0, u * (1 - v)}, {0, 1, (1 - u) * v}, {1, 1, u * v}} {
						r, g, bb, _ := i.At(b.Min.X+min(x0+int(q[0]), b.Dx()-1), b.Min.Y+min(y0+int(q[1]), b.Dy()-1)).RGBA()
						s[0] += q[2] * float64(r>>8)
						s[1] += q[2] * float64(g>>8)
						s[2] += q[2] * float64(bb>>8)
					}
				}
			}
			for c := 0; c < 3; c++ {
				o.Pix[o.PixOffset(x, y)+c] = uint8(max(0, min(255, s[c]/(n*n))))
			}
			o.Pix[o.PixOffset(x, y)+3] = 255
		}
	}
	return o
}
