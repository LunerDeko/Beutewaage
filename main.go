// Beutewaage – Item-Tabelle mit Screenshot-Erkennung und Bewertung.
package main

import (
	"bytes"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

var version = "0.7.0"

//go:embed start.json
var startItems []byte

//go:embed web/index.html
var seite string

type Item struct {
	Name       string `json:"name"`
	Preis      int64  `json:"preis"`
	Kg         int64  `json:"kg"`
	Wertung    int    `json:"wertung"`
	Seltenheit string `json:"seltenheit"`
	Kaufpreis  int64  `json:"kaufpreis,omitempty"`
	Sammeln    bool   `json:"sammeln,omitempty"`
}

type Einstellungen struct {
	Plaetze  int64  `json:"plaetze"`
	MaxKg    int64  `json:"maxKg"`
	RefPreis int64  `json:"refPreis"`
	RefKg    int64  `json:"refKg"`
	Gelb     int64  `json:"gelb"`
	Gruen    int64  `json:"gruen"`
	Sammeln  bool   `json:"sammeln"`
	Eingang  string `json:"eingang"`
	Taste    string `json:"taste"`
	Merken   bool   `json:"merken"`

	TresorKg      int64 `json:"tresorKg"`
	TresorPlaetze int64 `json:"tresorPlaetze"`
	TresorTipps   bool  `json:"tresorTipps"`
	ProKg         bool  `json:"proKg"`

	Auftraege   bool `json:"auftraege"`
	AuftragLila bool `json:"auftragLila,omitempty"` // nur noch für die Übernahme von 0.6
	AuftragTon  bool `json:"auftragTon"`
}

type Daten struct {
	Format        int           `json:"format"`
	Items         []Item        `json:"items"`
	Gesehen       []Item        `json:"gesehen,omitempty"`
	Belohnungen   []Belohnung   `json:"belohnungen"`
	Einstellungen Einstellungen `json:"einstellungen"`
}

// Urteil ist die Bewertung eines Items; das Overlay nutzt später dieselbe Funktion.
type Urteil struct {
	Prozent  int64  `json:"prozent"`
	Farbe    string `json:"farbe"` // gruen, gelb, rot, sammeln
	Warnung  bool   `json:"warnung"`
	ProKg    int64  `json:"proKg"`
	Benutzen int64  `json:"benutzen,omitempty"`
}

func (e Einstellungen) prozent(preis, kg int64) int64 {
	return int64(float64(preis) * float64(e.MaxKg+e.Plaetze*e.RefKg) * 100 / (float64(e.MaxKg+e.Plaetze*kg) * float64(e.RefPreis)))
}

func (e Einstellungen) bewerte(i Item) Urteil {
	u := Urteil{Prozent: e.prozent(i.Preis, i.Kg), ProKg: i.Preis / max(1, i.Kg)}
	switch {
	case i.Sammeln && e.Sammeln:
		u.Farbe = "sammeln"
	case i.Sammeln:
		u.Farbe = "rot"
	case u.Prozent >= e.Gruen:
		u.Farbe = "gruen"
	case u.Prozent >= e.Gelb:
		u.Farbe = "gelb"
	default:
		u.Farbe = "rot"
	}
	u.Warnung = i.Seltenheit == "Prismana" && !i.Sammeln && u.Prozent < e.Gruen
	if i.Kaufpreis > 0 {
		u.Benutzen = e.prozent(i.Kaufpreis, i.Kg)
	}
	return u
}

var seltenheiten = map[string]bool{"Prismana": true, "Orange": true, "Lila": true, "Blau": true, "Grün": true, "Grau": true, "": true}

func (i *Item) pruefe() error {
	i.Name = strings.Join(strings.Fields(i.Name), " ")
	switch {
	case i.Preis < 1 || i.Preis > 1e12:
		return errors.New("Der Preis muss eine ganze Zahl über 0 sein.")
	case i.Kg < 1 || i.Kg > 9999:
		return errors.New("Das Gewicht muss eine ganze Zahl über 0 sein.")
	case i.Wertung < 0 || i.Wertung > 5:
		return errors.New("Die Wertung geht von 1 bis 5.")
	case !seltenheiten[i.Seltenheit]:
		return errors.New("Diese Seltenheit gibt es nicht.")
	case i.Kaufpreis < 0 || i.Kaufpreis > 1e12:
		return errors.New("Der Kaufpreis darf nicht negativ sein.")
	case len(i.Name) > 200:
		return errors.New("Der Name ist zu lang.")
	}
	if i.Name == "" {
		i.Name = "Unbekannt"
	}
	return nil
}

func (e *Einstellungen) pruefe() error {
	if e.Plaetze < 1 || e.MaxKg < 1 || e.RefPreis < 1 || e.RefKg < 1 || e.Plaetze > 100000 || e.MaxKg > 100000 || e.RefKg > 9999 || e.RefPreis > 1e12 {
		return errors.New("Plätze, Gewicht und Maßstab müssen über 0 liegen.")
	}
	if e.Gelb < 1 || e.Gruen <= e.Gelb {
		return errors.New("Die Grenze für Grün muss über der Grenze für Gelb liegen.")
	}
	if e.TresorKg < 0 || e.TresorPlaetze < 0 || e.TresorKg > 100000 || e.TresorPlaetze > 100 {
		return errors.New("Die Angaben zum Tresor dürfen nicht negativ sein.")
	}
	if _, ok := tasten[e.Taste]; !ok {
		return errors.New("Diese Taste steht nicht zur Auswahl.")
	}
	e.Eingang = strings.TrimSpace(e.Eingang)
	if !filepath.IsAbs(e.Eingang) {
		return errors.New("Bitte gib den Eingangsordner mit vollem Pfad an.")
	}
	return nil
}

type App struct {
	mu    sync.Mutex
	d     Daten
	dir   string
	token string
	host  string
	conns int
	last  time.Time
	ov    *Overlay
	srv   *http.Server

	updMu   sync.Mutex
	wechsel bool
}

func dataDir() string {
	if v := os.Getenv("BEUTEWAAGE_DATEN"); v != "" {
		return v
	}
	b, err := os.UserConfigDir()
	if err != nil {
		b = "."
	}
	return filepath.Join(b, "Beutewaage")
}

func standard() Daten {
	home, _ := os.UserHomeDir()
	d := Daten{Format: 3, Belohnungen: standardBelohnungen(false), Einstellungen: Einstellungen{Plaetze: 21, MaxKg: 74, RefPreis: 6750, RefKg: 1, Gelb: 90, Gruen: 110, Sammeln: true, Taste: "Strg+F8", Merken: true, TresorKg: 17, TresorPlaetze: 3, TresorTipps: true, Auftraege: true, Eingang: filepath.Join(home, "Pictures", "Beutewaage-Eingang")}}
	_ = json.Unmarshal(startItems, &d.Items)
	return d
}

func liesDaten(p string) (Daten, error) {
	b, err := os.ReadFile(p)
	if err != nil {
		return Daten{}, err
	}
	d := standard()
	d.Items, d.Belohnungen, d.Format = nil, nil, 1
	if err := json.Unmarshal(b, &d); err != nil {
		return Daten{}, fmt.Errorf("defekt: %w", err)
	}
	if d.Format < 2 {
		d.ergaenzen()
	}
	if d.Format < 3 || len(d.Belohnungen) == 0 {
		d.Belohnungen = standardBelohnungen(d.Einstellungen.AuftragLila)
		d.Einstellungen.AuftragLila, d.Format = false, 3
	}
	return d, d.Einstellungen.pruefe()
}

// ergaenzen übernimmt beim ersten Start von 0.2 die neuen Items, ohne eigene Einträge anzufassen.
func (d *Daten) ergaenzen() {
	soll := map[[2]int64]int{}
	for _, n := range standard().Items {
		k := [2]int64{n.Preis, n.Kg}
		soll[k]++
		if !unbekannt(n.Name) {
			continue
		}
		da := 0
		for _, x := range d.Items {
			if x.Preis == n.Preis && x.Kg == n.Kg {
				da++
			}
		}
		if da < soll[k] {
			d.Items = append(d.Items, n)
		}
	}
	d.Format = 2
}

func unbekannt(n string) bool { return strings.HasPrefix(n, "Unbekannt") }

// aehnlich: gleiche Namen bis auf einzelne Lesefehler.
func aehnlich(a, b string) bool {
	x, y := []rune(strings.ToLower(a)), []rune(strings.ToLower(b))
	p := make([]int, len(y)+1)
	for j := range p {
		p[j] = j
	}
	for i := range x {
		v := p[0]
		p[0]++
		for j := range y {
			c := v
			if x[i] != y[j] {
				c++
			}
			v = p[j+1]
			p[j+1] = min(c, p[j+1]+1, p[j]+1)
		}
	}
	return p[len(y)]*3 <= max(len(x), len(y))
}

func (a *App) laden() error {
	if err := os.MkdirAll(a.dir, 0o755); err != nil {
		return err
	}
	p := filepath.Join(a.dir, "daten.json")
	d, err := liesDaten(p)
	switch {
	case err == nil:
		a.d = d
	case errors.Is(err, os.ErrNotExist):
		a.d = standard()
		if err := a.sichern(a.d); err != nil {
			return err
		}
	case errors.Is(err, os.ErrPermission):
		return err
	default:
		// Beschädigte Datei nie überschreiben: beiseitelegen, dann die letzte Sicherung nehmen.
		if e := os.Rename(p, filepath.Join(a.dir, "daten-defekt-"+time.Now().Format("20060102-150405")+".json")); e != nil {
			return e
		}
		if d, e := liesDaten(p + ".bak"); e == nil {
			a.d = d
		} else {
			a.d = standard()
		}
		if err := a.sichern(a.d); err != nil {
			return err
		}
	}
	_ = os.MkdirAll(a.d.Einstellungen.Eingang, 0o755)
	return nil
}

func (a *App) sichern(d Daten) error {
	b, err := json.MarshalIndent(d, "", " ")
	if err != nil {
		return err
	}
	p := filepath.Join(a.dir, "daten.json")
	if err := os.WriteFile(p+".neu", b, 0o644); err != nil {
		return err
	}
	if alt, err := os.ReadFile(p); err == nil {
		_ = os.WriteFile(p+".bak", alt, 0o644)
	}
	return os.Rename(p+".neu", p)
}

func antwort(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func fehler(w http.ResponseWriter, code int, msg string) {
	antwort(w, code, map[string]string{"fehler": msg})
}

func (a *App) stand() map[string]any {
	type zeile struct {
		Item
		Urteil Urteil `json:"urteil"`
	}
	z := make([]zeile, 0, len(a.d.Items))
	for _, i := range a.d.Items {
		z = append(z, zeile{i, a.d.Einstellungen.bewerte(i)})
	}
	return map[string]any{"items": z, "einstellungen": a.d.Einstellungen, "gesehen": a.d.Gesehen, "belohnungen": a.heimatStand(), "version": version, "datenordner": a.dir}
}

func (a *App) finde(preis, kg int64) int {
	for i, x := range a.d.Items {
		if x.Preis == preis && x.Kg == kg {
			return i
		}
	}
	return -1
}

func bildLesen(b []byte) (Karte, error) {
	im, err := bildOeffnen(b)
	if err != nil {
		return Karte{}, err
	}
	return erkenne(im)
}

func bildOeffnen(b []byte) (image.Image, error) {
	c, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, errors.New("Diese Datei ist kein lesbares Bild. Möglich sind PNG und JPG.")
	}
	if c.Width < 40 || c.Height < 40 || c.Width > 20000 || c.Height > 20000 || c.Width*c.Height > 60000000 {
		return nil, errors.New("Das Bild ist zu groß oder zu klein.")
	}
	im, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, errors.New("Das Bild ist beschädigt.")
	}
	return im, nil
}

// ergebnis ergänzt die gelesene Karte um Hinweise und vorhandene Einträge.
func (a *App) ergebnis(k Karte) map[string]any {
	a.mu.Lock()
	defer a.mu.Unlock()
	h := []string{}
	it := Item{Name: k.Name, Preis: int64(k.Preis), Kg: int64(k.Kg), Wertung: k.Wertung, Seltenheit: k.Seltenheit}
	r := map[string]any{}
	nimm := func(x Item) { it.Kaufpreis, it.Sammeln = x.Kaufpreis, x.Sammeln; r["alt"] = x }
	gefunden, andere := false, ""
	// Gleicher Preis und gleiches Gewicht: gleicher Name, kleiner Lesefehler oder noch namenloser Eintrag?
	for runde := 0; runde < 2 && !gefunden; runde++ {
		for _, x := range a.d.Items {
			if x.Preis != it.Preis || x.Kg != it.Kg {
				continue
			}
			if runde == 0 && !unbekannt(x.Name) && aehnlich(x.Name, it.Name) {
				if x.Name != it.Name {
					h = append(h, fmt.Sprintf("Gelesen wurde „%s“, gemeint ist wohl „%s“.", it.Name, x.Name))
				}
				it.Name = x.Name
				nimm(x)
				r["gleich"] = x == it
				gefunden = true
				break
			}
			if runde == 1 && unbekannt(x.Name) {
				nimm(x)
				h = append(h, fmt.Sprintf("Ersetzt den Eintrag „%s“.", x.Name))
				gefunden = true
				break
			}
			if !unbekannt(x.Name) {
				andere = x.Name
			}
		}
	}
	if !gefunden {
		for _, x := range a.d.Items {
			if strings.EqualFold(x.Name, it.Name) && !unbekannt(x.Name) {
				nimm(x)
				h = append(h, fmt.Sprintf("Steht schon mit Preis %d und %d kg in der Tabelle. Beim Übernehmen wird dieser Eintrag ersetzt.", x.Preis, x.Kg))
				andere = ""
				break
			}
		}
		if andere != "" {
			h = append(h, fmt.Sprintf("„%s“ hat denselben Preis und dasselbe Gewicht. Bitte prüfen, ob es wirklich ein anderes Item ist.", andere))
		}
	}
	if r["gleich"] != true && (k.Sicher < .6 || strings.Contains(it.Name, "?") || len([]rune(it.Name)) < 3) {
		h = append(h, "Nicht alles war gut lesbar. Bitte Name und Zahlen prüfen.")
	}
	if it.Seltenheit == "" {
		h = append(h, "Seltenheit nicht erkannt. Bitte auswählen.")
	}
	if it.Wertung == 0 {
		h = append(h, "Wertung nicht erkannt. Bitte eintragen.")
	} else if it.Kg <= 9 && int((it.Kg+2)/3) != it.Wertung {
		h = append(h, "Gewicht und Balken passen nicht so zusammen wie bei den bisherigen Items. Bitte das Gewicht prüfen.")
	}
	r["item"], r["hinweise"], r["urteil"] = it, h, a.d.Einstellungen.bewerte(it)
	return r
}

func istBild(n string) bool {
	switch strings.ToLower(filepath.Ext(n)) {
	case ".png", ".jpg", ".jpeg":
		return true
	}
	return false
}

func (a *App) eingangPfad(name string) (string, error) {
	if name == "" || name != filepath.Base(name) || strings.ContainsAny(name, `/\:`) || !istBild(name) {
		return "", errors.New("Ungültiger Dateiname.")
	}
	a.mu.Lock()
	p := filepath.Join(a.d.Einstellungen.Eingang, name)
	a.mu.Unlock()
	st, err := os.Lstat(p)
	if err != nil || !st.Mode().IsRegular() {
		return "", errors.New("Die Datei ist nicht mehr im Eingangsordner.")
	}
	if st.Size() > 60<<20 {
		return "", errors.New("Die Datei ist zu groß.")
	}
	return p, nil
}

func (a *App) routes() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; img-src 'self' blob: data:; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		_, _ = io.WriteString(w, seite)
	})
	m.HandleFunc("GET /api/stand", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		antwort(w, 200, a.stand())
	})
	m.HandleFunc("GET /api/verbunden", a.verbunden)
	// Schnittstelle fürs spätere Overlay: Preis und Gewicht rein, Item und Urteil raus.
	m.HandleFunc("GET /api/bewerten", func(w http.ResponseWriter, r *http.Request) {
		var i Item
		_, _ = fmt.Sscan(r.FormValue("preis"), &i.Preis)
		_, _ = fmt.Sscan(r.FormValue("kg"), &i.Kg)
		if err := i.pruefe(); err != nil {
			fehler(w, 400, err.Error())
			return
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		n := a.finde(i.Preis, i.Kg)
		if n >= 0 {
			i = a.d.Items[n]
		}
		antwort(w, 200, map[string]any{"item": i, "bekannt": n >= 0, "urteil": a.d.Einstellungen.bewerte(i)})
	})
	m.HandleFunc("POST /api/lesen", func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 60<<20))
		if err != nil {
			fehler(w, 413, "Das Bild ist zu groß.")
			return
		}
		k, err := bildLesen(b)
		if err != nil {
			fehler(w, 422, err.Error())
			return
		}
		antwort(w, 200, a.ergebnis(k))
	})
	m.HandleFunc("GET /api/eingang", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		dir := a.d.Einstellungen.Eingang
		a.mu.Unlock()
		es, err := os.ReadDir(dir)
		if err != nil {
			fehler(w, 404, "Der Eingangsordner wurde nicht gefunden: "+dir)
			return
		}
		n := []string{}
		for _, e := range es {
			if e.Type().IsRegular() && istBild(e.Name()) {
				n = append(n, e.Name())
			}
		}
		sort.Strings(n)
		antwort(w, 200, map[string]any{"dateien": n[:min(len(n), 100)], "gesamt": len(n)})
	})
	m.HandleFunc("GET /api/eingang/bild", func(w http.ResponseWriter, r *http.Request) {
		p, err := a.eingangPfad(r.FormValue("datei"))
		if err != nil {
			fehler(w, 404, err.Error())
			return
		}
		b, err := os.ReadFile(p)
		if err != nil {
			fehler(w, 500, "Die Datei konnte nicht gelesen werden.")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if strings.EqualFold(filepath.Ext(p), ".png") {
			w.Header().Set("Content-Type", "image/png")
		} else {
			w.Header().Set("Content-Type", "image/jpeg")
		}
		_, _ = w.Write(b)
	})
	m.HandleFunc("POST /api/eingang/lesen", func(w http.ResponseWriter, r *http.Request) {
		p, err := a.eingangPfad(r.FormValue("datei"))
		if err != nil {
			fehler(w, 404, err.Error())
			return
		}
		b, err := os.ReadFile(p)
		if err != nil {
			fehler(w, 500, "Die Datei konnte nicht gelesen werden.")
			return
		}
		k, err := bildLesen(b)
		if err != nil {
			fehler(w, 422, err.Error())
			return
		}
		antwort(w, 200, a.ergebnis(k))
	})
	m.HandleFunc("POST /api/eingang/loeschen", func(w http.ResponseWriter, r *http.Request) {
		p, err := a.eingangPfad(r.FormValue("datei"))
		if err == nil {
			err = os.Remove(p)
		}
		if err != nil {
			fehler(w, 500, "Der Screenshot konnte nicht gelöscht werden. Ist er noch in einem anderen Programm offen?")
			return
		}
		antwort(w, 200, map[string]bool{"ok": true})
	})
	m.HandleFunc("POST /api/ordner", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		p := a.d.Einstellungen.Eingang
		a.mu.Unlock()
		if err := os.MkdirAll(p, 0o755); err != nil {
			fehler(w, 500, "Der Ordner konnte nicht angelegt werden.")
			return
		}
		ordnerOeffnen(p)
		antwort(w, 200, map[string]bool{"ok": true})
	})
	m.HandleFunc("POST /api/item", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Item Item  `json:"item"`
			Alt  *Item `json:"alt"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&q) != nil {
			fehler(w, 400, "Bitte trage überall ganze Zahlen ein.")
			return
		}
		if err := q.Item.pruefe(); err != nil {
			fehler(w, 400, err.Error())
			return
		}
		a.aendern(w, func(d *Daten) error {
			pos := -1
			for i, x := range d.Items {
				if q.Alt != nil && x.Preis == q.Alt.Preis && x.Kg == q.Alt.Kg && x.Name == q.Alt.Name {
					pos = i
				}
			}
			for i, x := range d.Items {
				if i != pos && x.Preis == q.Item.Preis && x.Kg == q.Item.Kg && strings.EqualFold(x.Name, q.Item.Name) {
					return fmt.Errorf("„%s“ steht mit diesem Preis und Gewicht schon in der Tabelle.", x.Name)
				}
			}
			if pos >= 0 {
				d.Items[pos] = q.Item
			} else {
				d.Items = append(d.Items, q.Item)
			}
			d.vergessen(q.Item)
			return nil
		})
	})
	m.HandleFunc("POST /api/item/loeschen", func(w http.ResponseWriter, r *http.Request) {
		var q Item
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&q) != nil {
			fehler(w, 400, "Ungültige Anfrage.")
			return
		}
		a.aendern(w, func(d *Daten) error {
			for i, x := range d.Items {
				if x.Preis == q.Preis && x.Kg == q.Kg && x.Name == q.Name {
					d.Items = append(d.Items[:i], d.Items[i+1:]...)
					return nil
				}
			}
			return errors.New("Das Item gibt es nicht mehr.")
		})
	})
	m.HandleFunc("POST /api/einstellungen", func(w http.ResponseWriter, r *http.Request) {
		var e Einstellungen
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&e) != nil {
			fehler(w, 400, "Bitte trage überall ganze Zahlen ein.")
			return
		}
		if err := e.pruefe(); err != nil {
			fehler(w, 400, err.Error())
			return
		}
		if err := os.MkdirAll(e.Eingang, 0o755); err != nil {
			fehler(w, 400, "Der Eingangsordner konnte nicht angelegt werden.")
			return
		}
		a.aendern(w, func(d *Daten) error { d.Einstellungen = e; return nil })
		a.ov.taste(e.Taste)
	})
	m.HandleFunc("GET /api/update", a.updatePruefen)
	m.HandleFunc("POST /api/update", a.updateInstallieren)
	m.HandleFunc("GET /api/overlay", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		n := len(a.d.Gesehen)
		a.mu.Unlock()
		an, st := a.ov.stand()
		antwort(w, 200, map[string]any{"an": an, "status": st, "gesehen": n})
	})
	m.HandleFunc("POST /api/heimat/lesen", a.heimatLesen)
	m.HandleFunc("POST /api/heimat/belohnung", a.heimatSpeichern)
	m.HandleFunc("POST /api/heimat/loeschen", a.heimatLoeschen)
	m.HandleFunc("POST /api/ton", func(w http.ResponseWriter, r *http.Request) {
		spieleTon()
		antwort(w, 200, map[string]bool{"ok": true})
	})
	m.HandleFunc("POST /api/overlay", func(w http.ResponseWriter, r *http.Request) {
		a.ov.schalte(r.FormValue("an") == "1")
		antwort(w, 200, map[string]bool{"ok": true})
	})
	m.HandleFunc("POST /api/gesehen/verwerfen", func(w http.ResponseWriter, r *http.Request) {
		var q Item
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&q) != nil {
			fehler(w, 400, "Ungültige Anfrage.")
			return
		}
		a.ov.ignoriere(q)
		a.aendern(w, func(d *Daten) error { d.vergessen(q); return nil })
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Nur das eigene Fenster darf zugreifen.
		t := r.Header.Get("X-Token")
		if t == "" {
			t = r.URL.Query().Get("t")
		}
		if r.Host != a.host || t != a.token {
			http.Error(w, "Kein Zugriff", http.StatusForbidden)
			return
		}
		m.ServeHTTP(w, r)
	})
}

func (d *Daten) vergessen(i Item) {
	var n []Item
	for _, x := range d.Gesehen {
		if x.Preis != i.Preis || x.Kg != i.Kg {
			n = append(n, x)
		}
	}
	d.Gesehen = n
}

func (a *App) aendern(w http.ResponseWriter, f func(*Daten) error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	neu := a.d
	neu.Items = append([]Item{}, a.d.Items...)
	neu.Belohnungen = append([]Belohnung{}, a.d.Belohnungen...)
	neu.Gesehen = append([]Item(nil), a.d.Gesehen...)
	if err := f(&neu); err != nil {
		fehler(w, 409, err.Error())
		return
	}
	if err := a.sichern(neu); err != nil {
		fehler(w, 500, "Speichern fehlgeschlagen: "+err.Error())
		return
	}
	a.d = neu
	antwort(w, 200, a.stand())
}

// verbunden bleibt offen, solange das Fenster offen ist. Danach beendet sich das Programm.
func (a *App) verbunden(w http.ResponseWriter, r *http.Request) {
	f, ok := w.(http.Flusher)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	a.mu.Lock()
	a.conns++
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.conns--
		a.last = time.Now()
		a.mu.Unlock()
	}()
	for {
		if _, err := io.WriteString(w, ": da\n\n"); err != nil {
			return
		}
		f.Flush()
		select {
		case <-r.Context().Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}

func main() {
	loadTemplates()
	a := &App{dir: dataDir(), last: time.Now().Add(100 * time.Second)}
	inst := filepath.Join(a.dir, "instanz.txt")
	weiter := len(os.Args) > 1 && os.Args[1] == "-fortsetzen"
	alteAdresse := ""
	if b, err := os.ReadFile(inst); err == nil && weiter {
		alteAdresse = strings.TrimSpace(string(b))
	} else if err == nil {
		// Läuft schon? Dann nur das Fenster öffnen.
		u := strings.TrimSpace(string(b))
		if strings.HasPrefix(u, "http://127.0.0.1:") {
			c := http.Client{Timeout: time.Second}
			if r, err := c.Get(strings.Replace(u, "/?", "/api/stand?", 1)); err == nil {
				r.Body.Close()
				if r.StatusCode == 200 {
					fensterOeffnen(u)
					return
				}
			}
		}
	}
	if err := a.laden(); err != nil {
		meldung("Die Daten konnten nicht geladen werden:\n" + err.Error())
		return
	}
	var l net.Listener
	var err error
	// Nach einem Update übernimmt die neue Version Anschluss und Schlüssel, damit das Fenster offen bleibt.
	if p, e := url.Parse(alteAdresse); weiter && e == nil && p.Hostname() == "127.0.0.1" && len(p.Query().Get("t")) == 32 {
		if l, err = horche(p.Host); err == nil {
			a.token = p.Query().Get("t")
		}
	}
	if l == nil {
		weiter = false
		if l, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			meldung("Das Programm konnte nicht starten:\n" + err.Error())
			return
		}
		k := make([]byte, 16)
		_, _ = rand.Read(k)
		a.token = hex.EncodeToString(k)
	}
	a.host = l.Addr().String()
	u := "http://" + a.host + "/?t=" + a.token
	_ = os.WriteFile(inst, []byte(u), 0o600)
	defer os.Remove(inst)
	a.ov = neuesOverlay(a)
	a.dienst(l)
	go aufraeumen()
	if !weiter {
		fensterOeffnen(u)
	}
	for {
		time.Sleep(time.Second)
		a.mu.Lock()
		ende := !a.wechsel && a.conns == 0 && time.Since(a.last) > 20*time.Second
		a.mu.Unlock()
		if ende {
			return
		}
	}
}
