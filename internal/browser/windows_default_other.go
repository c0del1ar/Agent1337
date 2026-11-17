//go:build !windows

package browser

// windowsDefaultProgID tidak berlaku di luar Windows — OSDefaultBrowser
// hanya memanggilnya di branch windows; stub menjaga kompilasi lintas OS.
func windowsDefaultProgID() string { return "" }
