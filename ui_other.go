//go:build !windows

package main

import (
	"errors"
	"image"
	"image/draw"
	"image/png"
	"os"
)

// Nur zum Testen: Bild statt Bildschirm (BEUTEWAAGE_TESTBILD), Ausgabe in Datei.
func aufnahme(teil int) (*Img, int, int, error) {
	f, err := os.Open(os.Getenv("BEUTEWAAGE_TESTBILD"))
	if err != nil {
		return nil, 0, 0, errors.New("Das Overlay gibt es nur unter Windows.")
	}
	defer f.Close()
	i, err := png.Decode(f)
	if err != nil {
		return nil, 0, 0, err
	}
	b := i.Bounds()
	if teil == 2 {
		y := b.Dy() * 2 / 5
		h := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()/2))
		draw.Draw(h, h.Rect, i, image.Pt(0, y), draw.Src)
		return toImg(h), 0, y, nil
	}
	h := image.NewRGBA(image.Rect(0, 0, b.Dx()/2, b.Dy()))
	x := teil * (b.Dx() / 2)
	draw.Draw(h, h.Rect, i, image.Pt(x, 0), draw.Src)
	return toImg(h), x, 0, nil
}
func schirm() (int, int, int, int) {
	f, err := os.Open(os.Getenv("BEUTEWAAGE_TESTBILD"))
	if err == nil {
		defer f.Close()
		if c, _, err := image.DecodeConfig(f); err == nil {
			return c.Width / 2, 0, c.Width, c.Height
		}
	}
	return 960, 0, 1920, 1080
}
func uiThreadFest()                     {}
func uiStart(func(), func() bool)       {}
func uiTaste(m, k uint32, f func(bool)) { f(true) }
func uiZeige(img *image.NRGBA, x, y int, gilt func() bool) {
	if gilt != nil && !gilt() {
		return
	}
	p := os.Getenv("BEUTEWAAGE_TESTBILD")
	if p == "" {
		return
	}
	f, err := os.Open(p)
	if err != nil {
		return
	}
	i, _ := png.Decode(f)
	f.Close()
	o := image.NewRGBA(i.Bounds())
	draw.Draw(o, o.Rect, i, i.Bounds().Min, draw.Src)
	if img != nil {
		draw.Draw(o, img.Rect.Add(image.Pt(x, y)), img, image.Point{}, draw.Over)
	}
	g, _ := os.Create(p + ".overlay.png")
	_ = png.Encode(g, o)
	g.Close()
}

func zeile(x, y, w int) []uint8 {
	f, err := os.Open(os.Getenv("BEUTEWAAGE_TESTBILD"))
	if err != nil {
		return nil
	}
	defer f.Close()
	i, err := png.Decode(f)
	if err != nil {
		return nil
	}
	var o []uint8
	for k := 0; k < w; k++ {
		r, g, b, _ := i.At(x+k, y).RGBA()
		o = append(o, uint8(r>>8), uint8(g>>8), uint8(b>>8))
	}
	return o
}

func spieleTon() {}
