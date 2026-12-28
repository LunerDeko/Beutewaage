package main

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"strings"
)

// Belohnung ist etwas, nach dem in den täglichen Aufträgen gesucht wird.
type Belohnung struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Farben []string `json:"farben"`
	An     bool     `json:"an"`
	Muster []byte   `json:"muster,omitempty"`
}

const kristallID = "kristall" // fest eingebaut, wird an seinen Farben erkannt

func standardBelohnungen(lila bool) []Belohnung {
	f := []string{"Orange"}
	if lila {
		f = []string{"Lila", "Orange"}
	}
	return []Belohnung{{ID: kristallID, Name: "Regenbogenkristall", Farben: f, An: true}}
}

func (b Belohnung) passt(k kachel) bool {
	if !b.An {
		return false
	}
	for _, f := range b.Farben {
		if f == k.farbe {
			return b.istIn(k)
		}
	}
	return false
}

func (b Belohnung) istIn(k kachel) bool {
	if b.ID == kristallID {
		return k.kris
	}
	return !k.kris && musterAbstand(b.Muster, k.muster) <= musterGrenze
}

func (b *Belohnung) pruefe() error {
	b.Name = strings.Join(strings.Fields(b.Name), " ")
	if b.Name == "" || len(b.Name) > 200 {
		return errors.New("Bitte gib der Belohnung einen Namen.")
	}
	da := map[string]bool{}
	var f []string
	for _, x := range b.Farben {
		if x != "Blau" && x != "Lila" && x != "Orange" && x != "Grün" {
			return errors.New("Diese Farbe gibt es nicht.")
		}
		if !da[x] {
			da[x] = true
			f = append(f, x)
		}
	}
	b.Farben = f
	if len(f) == 0 {
		b.Farben = []string{}
	}
	return nil
}

func alsPNG(i image.Image) string {
	var b bytes.Buffer
	_ = png.Encode(&b, i)
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
}

func (a *App) heimatStand() []map[string]any {
	o := []map[string]any{}
	for _, b := range a.d.Belohnungen {
		m := map[string]any{"id": b.ID, "name": b.Name, "farben": b.Farben, "an": b.An, "fest": b.ID == kristallID}
		if len(b.Muster) > 0 {
			m["bild"] = alsPNG(musterBild(b.Muster))
		}
		o = append(o, m)
	}
	return o
}

// heimatLesen findet die Belohnungen auf einem Screenshot. Gespeichert wird hier nichts.
func (a *App) heimatLesen(w http.ResponseWriter, r *http.Request) {
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 60<<20))
	if err != nil {
		fehler(w, 413, "Das Bild ist zu groß.")
		return
	}
	src, err := bildOeffnen(b)
	if err != nil {
		fehler(w, 422, err.Error())
		return
	}
	im := toImg(src)
	type fund struct {
		Bild    string `json:"bild"`
		Muster  []byte `json:"muster"`
		Farbe   string `json:"farbe"`
		Bekannt string `json:"bekannt"`
	}
	fs := []fund{}
	var schon []kachel
	a.mu.Lock()
	bs := a.d.Belohnungen
	a.mu.Unlock()
	for _, k := range leseKarten(im) {
	naechste:
		for _, x := range k.ks {
			for _, s := range schon {
				if s.farbe == x.farbe && musterAbstand(s.muster, x.muster) <= musterGrenze {
					continue naechste
				}
			}
			schon = append(schon, x)
			f := fund{Bild: alsPNG(im.ausschnitt(x)), Muster: x.muster, Farbe: x.farbe}
			for _, b := range bs {
				if b.istIn(x) {
					f.Bekannt = b.Name
				}
			}
			fs = append(fs, f)
		}
	}
	if len(fs) == 0 {
		fehler(w, 422, "Auf dem Bild wurden keine Belohnungen gefunden. Die ganze Auftragskarte mit den vier Belohnungen und dem Senden-Knopf muss zu sehen sein.")
		return
	}
	antwort(w, 200, map[string]any{"funde": fs})
}

func (a *App) heimatSpeichern(w http.ResponseWriter, r *http.Request) {
	var q Belohnung
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&q) != nil {
		fehler(w, 400, "Ungültige Anfrage.")
		return
	}
	if err := q.pruefe(); err != nil {
		fehler(w, 400, err.Error())
		return
	}
	a.aendern(w, func(d *Daten) error {
		if q.ID != "" {
			for i := range d.Belohnungen {
				if b := &d.Belohnungen[i]; b.ID == q.ID {
					if b.ID != kristallID {
						b.Name = q.Name
					}
					b.Farben, b.An = q.Farben, q.An
					return nil
				}
			}
			return errors.New("Die Belohnung gibt es nicht mehr.")
		}
		if len(q.Muster) != musterN*musterN*4 {
			return errors.New("Zu dieser Belohnung fehlt das Farbmuster.")
		}
		if len(d.Belohnungen) >= 100 {
			return errors.New("Mehr als 100 Belohnungen sind nicht möglich.")
		}
		for _, b := range d.Belohnungen {
			if b.ID != kristallID && musterAbstand(b.Muster, q.Muster) <= musterGrenze {
				return errors.New("Diese Belohnung steht schon als „" + b.Name + "“ in deiner Liste. Dort kannst du weitere Farben auswählen.")
			}
		}
		k := make([]byte, 6)
		_, _ = rand.Read(k)
		q.ID = hex.EncodeToString(k)
		d.Belohnungen = append(d.Belohnungen, q)
		return nil
	})
}

func (a *App) heimatLoeschen(w http.ResponseWriter, r *http.Request) {
	id := r.FormValue("id")
	a.aendern(w, func(d *Daten) error {
		for i, b := range d.Belohnungen {
			if b.ID == id && id != kristallID {
				d.Belohnungen = append(d.Belohnungen[:i], d.Belohnungen[i+1:]...)
				return nil
			}
		}
		return errors.New("Die Belohnung gibt es nicht mehr.")
	})
}
