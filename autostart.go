package main

import "os"

// autostartRequested benar ketika proses diluncurkan Windows dari Run key
// (entri ditulis SetStartAtLogin dengan flag --autostart). -1 artinya tanpa
// argumen; bentuk ini cukup sederhana untuk tidak menambah dep flag.
func autostartRequested() bool {
	args := os.Args[1:]
	for _, a := range args {
		if a == "--autostart" {
			return true
		}
	}
	return false
}
