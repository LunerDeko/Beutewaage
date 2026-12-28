package main

import (
	"os"
	"testing"
)

func TestBewertung(t *testing.T) {
	e := standard().Einstellungen
	soll := map[string]int64{"Echo des Meeres": 51365, "Seelenbeben": 2415, "Mithrilerz": 151, "Violette Musiknote": 100, "Smaragdhalskette": 58, "Nachtgras": 23, "Vergoldeter Schlüssel": 1037, "Rostiger Eisenschlüssel": 103, "Prismarose": 163}
	paare := map[[2]int64]bool{}
	for _, i := range standard().Items {
		if s, ok := soll[i.Name]; ok && e.bewerte(i).Prozent != s {
			t.Errorf("%s: %d statt %d", i.Name, e.bewerte(i).Prozent, s)
		}
		paare[[2]int64{i.Preis, i.Kg}] = true
	}
	if len(paare) != 67 {
		t.Errorf("%d eindeutige Items", len(paare))
	}
}

// Die Screenshots liegen nicht im Repository. Ohne sie laufen nur die übrigen Tests.
func brauchtBilder(t *testing.T) {
	if _, err := os.Stat("/mnt/user-data/uploads/cdb247ee-image.png"); err != nil {
		t.Skip("keine Testbilder")
	}
}

func TestVersion(t *testing.T) {
	for _, x := range []struct {
		a, b string
		w    bool
	}{{"v0.3.1", "0.3.0", true}, {"v0.10.0", "0.9.9", true}, {"v0.3.0", "0.3.0", false}, {"v0.2.9", "0.3.0", false}, {"beta", "0.3.0", false}, {"v1.0", "0.3.0", false}} {
		if neuer(x.a, x.b) != x.w {
			t.Error(x)
		}
	}
}
