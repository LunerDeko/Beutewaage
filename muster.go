package main

import (
	"image"
	"image/color"
)

// Ein Muster ist ein grobes Farbbild (24 x 24 Punkte, RGBA) einer Belohnung ohne Hintergrund.
// Mehr merkt sich das Programm von einem Screenshot nicht.
const musterN = 24

// Bis zu diesem Abstand gelten zwei Muster als dieselbe Belohnung.
const musterGrenze = .37

// muster verkleinert das Icon und entfernt den Hintergrund. Der Hintergrund ist in jeder
// Zeile gleich und wird am linken Rand des Feldes abgelesen.
func (im *Img) muster(k kachel) []byte {
	out := make([]byte, musterN*musterN*4)
	s := float64(k.s)
	zelle := .72 * s / musterN
	mittel := func(x0, y0, x1, y1 float64) (r, g, b float64) {
		n := 0.0
		for y := int(y0); y < max(int(y0)+1, int(y1)); y++ {
			for x := int(x0); x < max(int(x0)+1, int(x1)); x++ {
				p, q, t := im.px(x, y)
				r, g, b, n = r+float64(p), g+float64(q), b+float64(t), n+1
			}
		}
		return r / n, g / n, b / n
	}
	for j := 0; j < musterN; j++ {
		y := float64(k.y) + .04*s + float64(j)*zelle
		hr, hg, hb := mittel(float64(k.x)+.05*s, y, float64(k.x)+.1*s, y+zelle)
		for i := 0; i < musterN; i++ {
			x := float64(k.x) + .14*s + float64(i)*zelle
			r, g, b := mittel(x, y, x+zelle, y+zelle)
			p := (j*musterN + i) * 4
			if d := abs(int(r-hr)) + abs(int(g-hg)) + abs(int(b-hb)); d > 60 {
				out[p], out[p+1], out[p+2], out[p+3] = byte(r), byte(g), byte(b), 255
			}
		}
	}
	return out
}

// musterAbstand: 0 = gleich, 1 = völlig verschieden. Die untersten Zeilen zählen nicht,
// weil dort die Anzahl steht.
func musterAbstand(a, b []byte) float64 {
	if len(a) != musterN*musterN*4 || len(b) != len(a) {
		return 1
	}
	best := 1.0
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			sum, n := 0.0, 0
			for j := 1; j < 21; j++ {
				for i := 1; i < musterN-1; i++ {
					p, q := (j*musterN+i)*4, ((j+dy)*musterN+i+dx)*4
					switch {
					case a[p+3] == 0 && b[q+3] == 0:
						continue
					case a[p+3] == 0 || b[q+3] == 0:
						sum += 1
					default:
						d := abs(int(a[p])-int(b[q])) + abs(int(a[p+1])-int(b[q+1])) + abs(int(a[p+2])-int(b[q+2]))
						sum += min(1, float64(d)/240)
					}
					n++
				}
			}
			if n > 30 {
				best = min(best, sum/float64(n))
			}
		}
	}
	return best
}

func musterBild(m []byte) image.Image {
	i := image.NewNRGBA(image.Rect(0, 0, musterN, musterN))
	if len(m) == len(i.Pix) {
		copy(i.Pix, m)
	}
	return i
}

func (im *Img) ausschnitt(k kachel) image.Image {
	o := image.NewRGBA(image.Rect(0, 0, k.s, k.s))
	for y := 0; y < k.s; y++ {
		for x := 0; x < k.s; x++ {
			r, g, b := im.px(k.x+x, k.y+y)
			o.SetRGBA(x, y, color.RGBA{uint8(r), uint8(g), uint8(b), 255})
		}
	}
	return o
}

// leseKarten sucht Auftragskarten in einem Screenshot beliebiger Größe.
func leseKarten(im *Img) []auftrag {
	for _, h := range []int{im.H, 720, 1080, 1440, 2160, 540, 3200} {
		if as := leseAuftraege(im, h); len(as) > 0 {
			return as
		}
	}
	return nil
}
