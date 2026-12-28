//go:build !windows

package main

import "fmt"

func fensterOeffnen(u string) { fmt.Println(u) }
func ordnerOeffnen(p string)  {}
func meldung(s string)        { fmt.Println(s) }
