package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Quelle der Updates. Nur beim Klick auf den Update-Knopf geht das Programm ins Internet.
var updateAPI = "https://api.github.com/repos/LunerDeko/Beutewaage/releases/latest"

const updateDatei = "Beutewaage.exe"

type ausgabe struct {
	Tag    string `json:"tag_name"`
	Text   string `json:"body"`
	Assets []struct {
		Name   string `json:"name"`
		URL    string `json:"browser_download_url"`
		Size   int64  `json:"size"`
		Digest string `json:"digest"`
	} `json:"assets"`
}

func versionsTeile(s string) (t [3]int, ok bool) {
	p := strings.Split(strings.TrimPrefix(strings.TrimSpace(s), "v"), ".")
	if len(p) != 3 {
		return t, false
	}
	for i := range p {
		n, err := strconv.Atoi(p[i])
		if err != nil || n < 0 {
			return t, false
		}
		t[i] = n
	}
	return t, true
}

func neuer(a, b string) bool {
	x, ok1 := versionsTeile(a)
	y, ok2 := versionsTeile(b)
	if !ok1 || !ok2 {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return x[i] > y[i]
		}
	}
	return false
}

func holeAusgabe(ctx context.Context) (*ausgabe, error) {
	q, err := http.NewRequestWithContext(ctx, "GET", updateAPI, nil)
	if err != nil {
		return nil, err
	}
	q.Header.Set("Accept", "application/vnd.github+json")
	q.Header.Set("User-Agent", "Beutewaage/"+version)
	r, err := http.DefaultClient.Do(q)
	if err != nil {
		return nil, errors.New("GitHub ist nicht erreichbar. Bitte prüfe deine Internetverbindung.")
	}
	defer r.Body.Close()
	switch r.StatusCode {
	case 200:
	case 404:
		return nil, errors.New("Im Repository gibt es noch keine veröffentlichte Version.")
	case 403, 429:
		return nil, errors.New("GitHub nimmt gerade keine weiteren Anfragen an. Versuch es in einer Stunde noch einmal.")
	default:
		return nil, fmt.Errorf("GitHub antwortet mit Fehler %d.", r.StatusCode)
	}
	var a ausgabe
	if json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&a) != nil {
		return nil, errors.New("Die Antwort von GitHub war nicht lesbar.")
	}
	return &a, nil
}

func (a *App) updatePruefen(w http.ResponseWriter, r *http.Request) {
	ctx, ab := context.WithTimeout(r.Context(), 15*time.Second)
	defer ab()
	g, err := holeAusgabe(ctx)
	if err != nil {
		fehler(w, 502, err.Error())
		return
	}
	antwort(w, 200, map[string]any{"jetzt": version, "neu": strings.TrimPrefix(g.Tag, "v"), "da": neuer(g.Tag, version), "text": g.Text})
}

// laden holt die neue Programmdatei und prüft sie gegen die Prüfsumme von GitHub.
func (g *ausgabe) laden(ctx context.Context, ziel string) error {
	for _, x := range g.Assets {
		if x.Name != updateDatei {
			continue
		}
		soll, ok := strings.CutPrefix(x.Digest, "sha256:")
		if !ok || len(soll) != 64 {
			return errors.New("Zu dieser Version fehlt die Prüfsumme. Das Update wurde nicht installiert.")
		}
		if strings.HasPrefix(updateAPI, "https://") && !strings.HasPrefix(x.URL, "https://github.com/LunerDeko/") {
			return errors.New("Die Download-Adresse gehört nicht zum Repository. Das Update wurde nicht installiert.")
		}
		q, err := http.NewRequestWithContext(ctx, "GET", x.URL, nil)
		if err != nil {
			return err
		}
		r, err := http.DefaultClient.Do(q)
		if err != nil {
			return errors.New("Der Download ist fehlgeschlagen. Bitte versuch es noch einmal.")
		}
		defer r.Body.Close()
		if r.StatusCode != 200 {
			return fmt.Errorf("Der Download ist fehlgeschlagen (Fehler %d).", r.StatusCode)
		}
		f, err := os.OpenFile(ziel, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
		if err != nil {
			return errors.New("In den Programmordner kann nicht geschrieben werden. Verschiebe Beutewaage zum Beispiel nach Dokumente.")
		}
		h := sha256.New()
		_, err = io.Copy(io.MultiWriter(f, h), io.LimitReader(r.Body, 200<<20))
		if e := f.Close(); err == nil {
			err = e
		}
		if err != nil {
			os.Remove(ziel)
			return errors.New("Der Download wurde unterbrochen. Bitte versuch es noch einmal.")
		}
		if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), soll) {
			os.Remove(ziel)
			return errors.New("Die Prüfsumme stimmt nicht. Das Update wurde nicht installiert.")
		}
		return nil
	}
	return fmt.Errorf("Zur Version %s fehlt die Datei %s.", g.Tag, updateDatei)
}

func (a *App) updateInstallieren(w http.ResponseWriter, r *http.Request) {
	if !a.updMu.TryLock() {
		fehler(w, 409, "Das Update läuft schon.")
		return
	}
	defer a.updMu.Unlock()
	ctx, ab := context.WithTimeout(context.Background(), 5*time.Minute)
	defer ab()
	g, err := holeAusgabe(ctx)
	if err != nil {
		fehler(w, 502, err.Error())
		return
	}
	if !neuer(g.Tag, version) {
		fehler(w, 409, "Du hast schon die neueste Version.")
		return
	}
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		fehler(w, 500, "Die Programmdatei wurde nicht gefunden.")
		return
	}
	if err := g.laden(ctx, exe+".neu"); err != nil {
		fehler(w, 502, err.Error())
		return
	}
	// Eine laufende Datei lässt sich unter Windows umbenennen, aber nicht überschreiben.
	_ = os.Remove(exe + ".alt")
	if err := os.Rename(exe, exe+".alt"); err != nil {
		os.Remove(exe + ".neu")
		fehler(w, 500, "Die alte Version ließ sich nicht ersetzen.")
		return
	}
	if err := os.Rename(exe+".neu", exe); err != nil {
		_ = os.Rename(exe+".alt", exe)
		os.Remove(exe + ".neu")
		fehler(w, 500, "Die neue Version ließ sich nicht einsetzen.")
		return
	}
	antwort(w, 200, map[string]string{"neu": strings.TrimPrefix(g.Tag, "v")})
	go a.uebergeben(exe)
}

// uebergeben startet die neue Version am selben Anschluss. Meldet sie sich nicht, läuft die alte weiter.
func (a *App) uebergeben(exe string) {
	time.Sleep(400 * time.Millisecond) // Antwort noch ausliefern
	a.ov.schalte(false)
	uiTaste(0, 0, func(bool) {})
	a.mu.Lock()
	a.wechsel = true
	a.mu.Unlock()
	time.Sleep(200 * time.Millisecond)
	a.srv.Close()
	c := exec.Command(exe, "-fortsetzen")
	if err := c.Start(); err == nil {
		tot := make(chan struct{})
		go func() { _ = c.Wait(); close(tot) }()
		k := http.Client{Timeout: time.Second}
		ende := time.Now().Add(20 * time.Second)
	warten:
		for time.Now().Before(ende) {
			if r, err := k.Get("http://" + a.host + "/api/stand?t=" + a.token); err == nil {
				r.Body.Close()
				if r.StatusCode == 200 {
					os.Exit(0)
				}
			}
			select {
			case <-tot:
				break warten
			case <-time.After(300 * time.Millisecond):
			}
		}
		_ = c.Process.Kill()
		select {
		case <-tot:
		case <-time.After(3 * time.Second):
		}
	}
	_ = os.Rename(exe, exe+".defekt")
	if os.Rename(exe+".alt", exe) == nil {
		_ = os.Remove(exe + ".defekt")
	}
	if l, err := horche(a.host); err == nil {
		a.dienst(l)
	} else {
		meldung("Das Update hat nicht geklappt. Bitte starte Beutewaage neu.")
		os.Exit(1)
	}
	a.mu.Lock()
	a.wechsel, a.last = false, time.Now()
	t := a.d.Einstellungen.Taste
	a.mu.Unlock()
	a.ov.taste(t)
}

// horche wartet kurz, bis der Anschluss der vorigen Version frei ist.
func horche(host string) (l net.Listener, err error) {
	for i := 0; i < 40; i++ {
		if l, err = net.Listen("tcp", host); err == nil {
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
	return
}

func (a *App) dienst(l net.Listener) {
	s := &http.Server{Handler: a.routes()}
	a.srv = s
	go func() { _ = s.Serve(l) }()
}

// aufraeumen löscht die vorige Version, sobald sie beendet ist.
func aufraeumen() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	for i := 0; i < 20; i++ {
		if err := os.Remove(exe + ".alt"); err == nil || errors.Is(err, os.ErrNotExist) {
			return
		}
		time.Sleep(time.Second)
	}
}
