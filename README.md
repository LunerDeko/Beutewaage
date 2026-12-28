# Beutewaage

Windows-Programm, das Fundstücke nach Preis, Gewicht und Inventarplatz bewertet. Es liest Item-Karten aus eigenen Screenshots und zeigt auf Wunsch ein Overlay beim Durchsuchen.

**Herunterladen:** `Beutewaage.exe` unter [Releases](https://github.com/LunerDeko/Beutewaage/releases/latest)

- Warnt bei den täglichen Aufträgen, bevor man einen gesuchten Kristall wegaktualisiert.
- Liest nur Bildschirmpixel und eigene Screenshots, keine Spieldateien und keinen Speicher.
- Klickt und drückt nichts. Aufnahmen werden sofort verworfen.
- Der Herausgeber des Spiels hat das Overlay weder erlaubt noch ausdrücklich verboten. Nutzung auf eigenes Risiko.

## Neue Version veröffentlichen

1. In `main.go` die Zeile `var version = "…"` erhöhen (Format X.Y.Z).
2. `NEUERUNGEN.md` anpassen. Der Text erscheint im Update-Fenster.
3. Auf `main` hochladen. GitHub baut und veröffentlicht die Version selbst.

## Selbst bauen

`go build -ldflags "-s -w -H windowsgui" -o Beutewaage.exe .` (Go 1.27)

©Pawprint Interactive Entertainment Pte. Ltd.,fan-made, not official
