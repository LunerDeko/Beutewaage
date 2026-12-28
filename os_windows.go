package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"
)

func fensterOeffnen(u string) {
	for _, p := range []string{`Microsoft\Edge\Application\msedge.exe`, `Google\Chrome\Application\chrome.exe`} {
		for _, v := range []string{"ProgramFiles(x86)", "ProgramFiles", "LocalAppData"} {
			if os.Getenv(v) == "" {
				continue
			}
			exe := filepath.Join(os.Getenv(v), p)
			if _, err := os.Stat(exe); err == nil && exec.Command(exe, "--app="+u, "--window-size=1240,860").Start() == nil {
				return
			}
		}
	}
	if exec.Command("rundll32", "url.dll,FileProtocolHandler", u).Start() != nil {
		meldung("Es wurde kein Browser gefunden, der das Fenster anzeigen kann.")
	}
}

func ordnerOeffnen(p string) { _ = exec.Command("explorer", p).Start() }

func meldung(s string) {
	t, _ := syscall.UTF16PtrFromString(s)
	c, _ := syscall.UTF16PtrFromString("Beutewaage")
	_, _, _ = syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), 0x30)
}
