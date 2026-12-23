package tools

import "agent1337/internal/browser"

// findChromium delegasi ke browser.FindChromium — logika pencarian
// binary Chromium/Chrome dipindah ke paket browser (ADR 0004) supaya
// satu sumber untuk dua konsumen: tool web_crawl dan session manager
// browser profil persisten. Urutan pencarian & error yang sama:
// env AGENT1337_CHROMIUM → PATH → cache Playwright → lokasi umum OS.
func findChromium() (string, error) {
	return browser.FindChromium()
}
