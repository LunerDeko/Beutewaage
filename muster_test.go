package main

import (
	"fmt"
	"testing"
)

func TestMuster(t *testing.T) {
	brauchtBilder(t)
	namen := map[string][][4]string{
		"2b3fb1d2": {{"haus", "muenze", "kristall", "ring"}, {"haus", "muenze", "kristall", "ring"}, {"haus", "muenze", "stern", "ring"}, {"haus", "muenze", "staub", "ring"}, {"haus", "muenze", "staub", "ring"}},
		"3ce35d6e": {{"haus", "muenze", "kristall", "ring"}, {"haus", "muenze", "staub", "ring"}, {"haus", "muenze", "kristall", "ring"}, {"haus", "muenze", "staub", "ring"}, {"haus", "muenze", "stern", "ring"}},
		"8a18d174": {{"haus", "muenze", "kristall", "ring"}},
	}
	type e struct {
		n string
		m []byte
	}
	var alle []e
	for id, n := range namen {
		for _, f := range []float64{.7, 1, 1.4} {
			as := leseKarten(toImg(scale(loadPic(id), f)))
			if len(as) != len(n) {
				t.Fatalf("%s %v: %d Karten", id, f, len(as))
			}
			for i, a := range as {
				for j, k := range a.ks {
					alle = append(alle, e{n[i][j], k.muster})
				}
			}
		}
	}
	gleich, fremd := 0.0, 1.0
	for i := range alle {
		for j := range i {
			d := musterAbstand(alle[i].m, alle[j].m)
			if alle[i].n == alle[j].n {
				gleich = max(gleich, d)
			} else {
				fremd = min(fremd, d)
			}
		}
	}
	fmt.Printf("%d Felder, gleich höchstens %.3f, verschieden mindestens %.3f\n", len(alle), gleich, fremd)
	if gleich > musterGrenze-.03 || fremd < musterGrenze+.05 {
		t.Error("Muster lassen sich nicht sicher trennen")
	}
}
