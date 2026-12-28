package main

import (
	"errors"
	"image"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

var (
	user32 = syscall.NewLazyDLL("user32.dll")
	gdi32  = syscall.NewLazyDLL("gdi32.dll")
	kern32 = syscall.NewLazyDLL("kernel32.dll")

	pRegisterClassEx   = user32.NewProc("RegisterClassExW")
	pCreateWindowEx    = user32.NewProc("CreateWindowExW")
	pDefWindowProc     = user32.NewProc("DefWindowProcW")
	pPeekMessage       = user32.NewProc("PeekMessageW")
	pTranslateMessage  = user32.NewProc("TranslateMessage")
	pDispatchMessage   = user32.NewProc("DispatchMessageW")
	pShowWindow        = user32.NewProc("ShowWindow")
	pSetWindowPos      = user32.NewProc("SetWindowPos")
	pUpdateLayered     = user32.NewProc("UpdateLayeredWindow")
	pRegisterHotKey    = user32.NewProc("RegisterHotKey")
	pUnregisterHotKey  = user32.NewProc("UnregisterHotKey")
	pGetAsyncKeyState  = user32.NewProc("GetAsyncKeyState")
	pGetForeground     = user32.NewProc("GetForegroundWindow")
	pMonitorFromWindow = user32.NewProc("MonitorFromWindow")
	pGetMonitorInfo    = user32.NewProc("GetMonitorInfoW")
	pGetDC             = user32.NewProc("GetDC")
	pReleaseDC         = user32.NewProc("ReleaseDC")
	pSetDpiContext     = user32.NewProc("SetProcessDpiAwarenessContext")
	pSetDpiAware       = user32.NewProc("SetProcessDPIAware")
	pCreateCompatDC    = gdi32.NewProc("CreateCompatibleDC")
	pDeleteDC          = gdi32.NewProc("DeleteDC")
	pCreateDIB         = gdi32.NewProc("CreateDIBSection")
	pSelectObject      = gdi32.NewProc("SelectObject")
	pDeleteObject      = gdi32.NewProc("DeleteObject")
	pBitBlt            = gdi32.NewProc("BitBlt")
	pGetModuleHandle   = kern32.NewProc("GetModuleHandleW")
)

type punkt struct{ X, Y int32 }
type rechteck struct{ L, T, R, B int32 }
type monitorInfo struct {
	Size          uint32
	Monitor, Work rechteck
	Flags         uint32
}
type nachricht struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      punkt
	Private uint32
}
type fensterklasse struct {
	Size, Style            uint32
	WndProc                uintptr
	ClsExtra, WndExtra     int32
	Instance, Icon, Cursor uintptr
	Background             uintptr
	MenuName, ClassName    *uint16
	IconSm                 uintptr
}
type bitmapInfo struct {
	Size                   uint32
	Width, Height          int32
	Planes, BitCount       uint16
	Compression, SizeImage uint32
	XPels, YPels           int32
	ClrUsed, ClrImportant  uint32
	Colors                 [4]uint32
}

func init() {
	// Echte Pixel statt skalierter Koordinaten. -4 = PER_MONITOR_AWARE_V2
	if pSetDpiContext.Find() == nil {
		if r, _, _ := pSetDpiContext.Call(^uintptr(3)); r != 0 {
			return
		}
	}
	_, _, _ = pSetDpiAware.Call()
}

// dib ist eine 32-Bit-Bitmap, auf deren Pixel Go direkt zugreift.
type dib struct {
	dc, bmp, alt uintptr
	bits         unsafe.Pointer
	w, h         int
}

func neueDib(w, h int) (*dib, error) {
	d := &dib{w: w, h: h}
	d.dc, _, _ = pCreateCompatDC.Call(0)
	if d.dc == 0 {
		return nil, errors.New("Windows stellt keinen Zeichenbereich bereit.")
	}
	bi := bitmapInfo{Size: 40, Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32}
	d.bmp, _, _ = pCreateDIB.Call(d.dc, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&d.bits)), 0, 0)
	if d.bmp == 0 || d.bits == nil {
		_, _, _ = pDeleteDC.Call(d.dc)
		return nil, errors.New("Windows stellt keine Bitmap bereit.")
	}
	d.alt, _, _ = pSelectObject.Call(d.dc, d.bmp)
	return d, nil
}

func (d *dib) pixel() []byte { return unsafe.Slice((*byte)(d.bits), d.w*d.h*4) }

func (d *dib) frei() {
	_, _, _ = pSelectObject.Call(d.dc, d.alt)
	_, _, _ = pDeleteObject.Call(d.bmp)
	_, _, _ = pDeleteDC.Call(d.dc)
}

func monitor() (rechteck, bool) {
	fg, _, _ := pGetForeground.Call()
	m, _, _ := pMonitorFromWindow.Call(fg, 1) // 1 = sonst Hauptbildschirm
	mi := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
	r, _, _ := pGetMonitorInfo.Call(m, uintptr(unsafe.Pointer(&mi)))
	return mi.Monitor, r != 0
}

// schirm liefert Mitte, Oberkante, Breite und Höhe des aktiven Bildschirms.
func schirm() (int, int, int, int) {
	m, _ := monitor()
	return int(m.L+m.R) / 2, int(m.T), int(m.R - m.L), int(m.B - m.T)
}

func uiThreadFest() { runtime.LockOSThread() }

var (
	flaechen [3]*dib
	bilder   [3]*Img
)

// aufnahme kopiert die linke (0) oder rechte (1) Hälfte oder den Auftragsstreifen (2) des Bildschirms mit dem aktiven Fenster
// in den Arbeitsspeicher. Es wird nichts gespeichert.
func aufnahme(teil int) (*Img, int, int, error) {
	m, ok := monitor()
	w, h := int(m.R-m.L)/2, int(m.B-m.T)
	x0, y0 := int(m.L)+teil*w, int(m.T)
	if teil == 2 { // ganze Breite, nur der Streifen mit den Belohnungen der Aufträge
		w, x0, y0, h = int(m.R-m.L), int(m.L), y0+h*2/5, h/2
	}
	if !ok || w <= 0 || h <= 0 {
		return nil, 0, 0, errors.New("Der Bildschirm wurde nicht gefunden.")
	}
	flaeche, bild := flaechen[teil], bilder[teil]
	if flaeche == nil || flaeche.w != w || flaeche.h != h {
		if flaeche != nil {
			flaeche.frei()
			flaechen[teil] = nil
		}
		d, err := neueDib(w, h)
		if err != nil {
			return nil, 0, 0, err
		}
		flaeche = d
		bild = &Img{W: w, H: h, RGB: make([]uint8, w*h*3), Min: make([]uint8, w*h)}
		flaechen[teil], bilder[teil] = flaeche, bild
	}
	s, _, _ := pGetDC.Call(0)
	if s == 0 {
		return nil, 0, 0, errors.New("Der Bildschirm lässt sich gerade nicht lesen.")
	}
	r, _, _ := pBitBlt.Call(flaeche.dc, 0, 0, uintptr(w), uintptr(h), s, uintptr(x0), uintptr(y0), 0x00CC0020)
	_, _, _ = pReleaseDC.Call(0, s)
	if r == 0 {
		return nil, 0, 0, errors.New("Der Bildschirm lässt sich gerade nicht lesen.")
	}
	p := flaeche.pixel()
	hell := false
	for i, j := 0, 0; j < len(p); i, j = i+1, j+4 {
		b, g, r := p[j], p[j+1], p[j+2]
		bild.RGB[i*3], bild.RGB[i*3+1], bild.RGB[i*3+2] = r, g, b
		bild.Min[i] = min(r, g, b)
		hell = hell || r|g|b != 0
	}
	if !hell {
		return nil, 0, 0, errors.New("Windows liefert nur ein schwarzes Bild. Das Spiel muss im randlosen Vollbild laufen.")
	}
	return bild, x0, y0, nil
}

var uiAuftraege = make(chan func(), 64)
var fenster uintptr

func uiStart(taste func(), esc func() bool) {
	bereit := make(chan bool)
	go func() {
		runtime.LockOSThread()
		inst, _, _ := pGetModuleHandle.Call(0)
		name, _ := syscall.UTF16PtrFromString("BeutewaageOverlay")
		wc := fensterklasse{WndProc: syscall.NewCallback(func(h, m, w, l uintptr) uintptr {
			if uint32(m) == 0x84 { // WM_NCHITTEST: Klicks gehen immer durch
				return ^uintptr(0)
			}
			r, _, _ := pDefWindowProc.Call(h, m, w, l)
			return r
		}), Instance: inst, ClassName: name}
		wc.Size = uint32(unsafe.Sizeof(wc))
		_, _, _ = pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc)))
		// LAYERED | TRANSPARENT | TOPMOST | TOOLWINDOW | NOACTIVATE
		const stil = 0x80000 | 0x20 | 0x8 | 0x80 | 0x08000000
		fenster, _, _ = pCreateWindowEx.Call(stil, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(name)), 0x80000000, 0, 0, 1, 1, 0, 0, inst, 0)
		close(bereit)
		var m nachricht
		gedrueckt := false
		for {
			// Esc nur mitlesen, das Spiel bekommt die Taste ganz normal
			k, _, _ := pGetAsyncKeyState.Call(0x1B)
			if j := k&0x8000 != 0; j != gedrueckt {
				gedrueckt = j
				if j && esc() {
					_, _, _ = pShowWindow.Call(fenster, 0)
				}
			}
			for {
				r, _, _ := pPeekMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, 1)
				if r == 0 {
					break
				}
				if m.Message == 0x312 { // WM_HOTKEY
					taste()
					continue
				}
				_, _, _ = pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
				_, _, _ = pDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
			}
			select {
			case f := <-uiAuftraege:
				f()
			case <-time.After(20 * time.Millisecond):
			}
		}
	}()
	<-bereit
}

func uiTaste(mod, k uint32, f func(bool)) {
	uiAuftraege <- func() {
		_, _, _ = pUnregisterHotKey.Call(0, 1)
		if k == 0 {
			f(true)
			return
		}
		r, _, _ := pRegisterHotKey.Call(0, 1, uintptr(mod|0x4000), uintptr(k))
		f(r != 0)
	}
}

func uiZeige(img *image.NRGBA, x, y int, gilt func() bool) {
	uiAuftraege <- func() {
		if gilt != nil && !gilt() {
			return
		}
		if img == nil {
			_, _, _ = pShowWindow.Call(fenster, 0)
			return
		}
		w, h := img.Rect.Dx(), img.Rect.Dy()
		d, err := neueDib(w, h)
		if err != nil {
			return
		}
		defer d.frei()
		p := d.pixel()
		for i := 0; i < w*h; i++ {
			a := uint32(img.Pix[i*4+3])
			p[i*4] = uint8(uint32(img.Pix[i*4+2]) * a / 255)
			p[i*4+1] = uint8(uint32(img.Pix[i*4+1]) * a / 255)
			p[i*4+2] = uint8(uint32(img.Pix[i*4]) * a / 255)
			p[i*4+3] = uint8(a)
		}
		pos, gr, null := punkt{int32(x), int32(y)}, punkt{int32(w), int32(h)}, punkt{}
		blend := [4]byte{0, 0, 255, 1} // AC_SRC_OVER, volle Deckkraft, Alpha je Pixel
		_, _, _ = pUpdateLayered.Call(fenster, 0, uintptr(unsafe.Pointer(&pos)), uintptr(unsafe.Pointer(&gr)), d.dc, uintptr(unsafe.Pointer(&null)), 0, uintptr(unsafe.Pointer(&blend)), 2)
		_, _, _ = pShowWindow.Call(fenster, 8) // zeigen, ohne den Fokus zu nehmen
		// immer im Vordergrund, ohne Größe, Position oder Fokus zu ändern
		_, _, _ = pSetWindowPos.Call(fenster, ^uintptr(0), 0, 0, 0, 0, 0x0001|0x0002|0x0010)
	}
}

var probeDib *dib // gehört allein der Wache

// zeile liest ein kurzes Stück einer Bildschirmzeile.
func zeile(x, y, w int) []uint8 {
	if probeDib == nil || probeDib.w < w {
		if probeDib != nil {
			probeDib.frei()
			probeDib = nil
		}
		d, err := neueDib(w, 1)
		if err != nil {
			return nil
		}
		probeDib = d
	}
	s, _, _ := pGetDC.Call(0)
	if s == 0 {
		return nil
	}
	r, _, _ := pBitBlt.Call(probeDib.dc, 0, 0, uintptr(w), 1, s, uintptr(x), uintptr(y), 0x00CC0020)
	_, _, _ = pReleaseDC.Call(0, s)
	if r == 0 {
		return nil
	}
	p := probeDib.pixel()
	o := make([]uint8, w*3)
	for i := 0; i < w; i++ {
		o[i*3], o[i*3+1], o[i*3+2] = p[i*4+2], p[i*4+1], p[i*4]
	}
	return o
}

var tonDaten = tonDatei() // muss beim Abspielen im Speicher bleiben

func spieleTon() {
	// SND_ASYNC | SND_NODEFAULT | SND_MEMORY
	_, _, _ = syscall.NewLazyDLL("winmm.dll").NewProc("PlaySoundW").Call(uintptr(unsafe.Pointer(&tonDaten[0])), 0, 0x1|0x2|0x4)
}
